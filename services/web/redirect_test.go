package web

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// redirectingStorage stands in for S3 in "podsync" mode: feeds are served, episodes redirected.
type redirectingStorage struct {
	feeds   map[string]string
	signErr error
}

func (s redirectingStorage) Open(name string) (http.File, error) {
	body, ok := s.feeds[strings.TrimPrefix(name, "/")]
	if !ok {
		return nil, os.ErrNotExist
	}
	return memoryFile{Reader: bytes.NewReader([]byte(body)), name: name, size: int64(len(body))}, nil
}

func (s redirectingStorage) RedirectURL(name string) (string, bool, error) {
	if strings.HasSuffix(name, ".xml") {
		return "", false, nil
	}
	if s.signErr != nil {
		return "", false, s.signErr
	}
	return "https://bucket.example.test" + name + "?X-Amz-Signature=sig", true, nil
}

type memoryFile struct {
	*bytes.Reader
	name string
	size int64
}

func (f memoryFile) Close() error                       { return nil }
func (f memoryFile) Readdir(int) ([]os.FileInfo, error) { return nil, os.ErrInvalid }
func (f memoryFile) Stat() (os.FileInfo, error)         { return f, nil }
func (f memoryFile) Name() string                       { return f.name }
func (f memoryFile) Size() int64                        { return f.size }
func (f memoryFile) Mode() os.FileMode                  { return 0o444 }
func (f memoryFile) ModTime() time.Time                 { return time.Time{} }
func (f memoryFile) IsDir() bool                        { return false }
func (f memoryFile) Sys() interface{}                   { return nil }

func serveFrom(storage http.FileSystem, method, path string) *httptest.ResponseRecorder {
	srv := New(Config{Port: 8080}, storage, nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestEpisodesRedirectToSignedURLs(t *testing.T) {
	storage := redirectingStorage{feeds: map[string]string{"news.xml": "<rss/>"}}

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := serveFrom(storage, method, "/news/ep1.mp3")
		require.Equal(t, http.StatusFound, rec.Code, method)
		assert.Equal(t, "https://bucket.example.test/news/ep1.mp3?X-Amz-Signature=sig", rec.Header().Get("Location"), method)
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "a signed URL expires, so the redirect is never cached")
	}

	// Feeds are served, not redirected.
	rec := serveFrom(storage, http.MethodGet, "/news.xml")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "<rss/>", rec.Body.String())
}

func TestEpisodeRedirectsAreTheSameForEveryone(t *testing.T) {
	storage := redirectingStorage{}
	srv := New(Config{Port: 8080}, storage, nil)
	var first string
	for who, req := range withCredentials("/news/ep1.mp3") {
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusFound, rec.Code, who)
		if first == "" {
			first = rec.Header().Get("Location")
		}
		assert.Equal(t, first, rec.Header().Get("Location"), who)
	}
}

func TestSigningFailureIsAGatewayError(t *testing.T) {
	rec := serveFrom(redirectingStorage{signErr: errors.New("no credentials")}, http.MethodGet, "/news/ep1.mp3")
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.NotContains(t, rec.Body.String(), "no credentials", "the reason is logged, not sent")
}

// Local storage never redirects: it is served exactly as before.
func TestLocalStorageIsServedDirectly(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(dir+"/news", 0o755))
	require.NoError(t, os.WriteFile(dir+"/news/ep1.mp3", []byte("audio"), 0o644))
	rec := serveFrom(http.Dir(dir), http.MethodGet, "/news/ep1.mp3")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "audio", rec.Body.String())
}
