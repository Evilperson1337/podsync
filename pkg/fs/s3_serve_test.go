package fs

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeBucket is a tiny path-style S3 endpoint for one bucket. Signed requests are always allowed;
// anonymous ones only when public is set.
type fakeBucket struct {
	objects map[string]string
	public  bool
}

func (b *fakeBucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Signed in a header (API calls) or in the query string (presigned URLs).
	signed := r.Header.Get("Authorization") != "" || r.URL.Query().Get("X-Amz-Signature") != ""
	if !signed && !b.public {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<Error><Code>AccessDenied</Code><Message>denied</Message></Error>`)
		return
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	if len(parts) < 2 || parts[1] == "" {
		// ListObjectsV2 on the bucket.
		var keys []string
		for k := range b.objects {
			keys = append(keys, k)
		}
		w.Header().Set("Content-Type", "application/xml")
		_, _ = fmt.Fprint(w, `<ListBucketResult><Name>podsync</Name><KeyCount>`, len(keys), `</KeyCount>`)
		if len(keys) > 0 {
			_, _ = fmt.Fprintf(w, `<Contents><Key>%s</Key><Size>1</Size></Contents>`, keys[0])
		}
		_, _ = io.WriteString(w, `</ListBucketResult>`)
		return
	}
	body, ok := b.objects[parts[1]]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code><Message>missing</Message></Error>`)
		return
	}
	w.Header().Set("Last-Modified", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Format(http.TimeFormat))
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.WriteString(w, body)
}

func newFakeS3(t *testing.T, bucket *fakeBucket, serve string) *S3 {
	t.Helper()
	server := httptest.NewServer(bucket)
	t.Cleanup(server.Close)
	sess, err := session.NewSession(aws.NewConfig().
		WithEndpoint(server.URL).
		WithRegion("us-east-1").
		WithS3ForcePathStyle(true).
		WithCredentials(credentials.NewStaticCredentials("synthetic-key", "synthetic-secret", "")))
	require.NoError(t, err)
	return &S3{api: s3.New(sess), bucket: "podsync", serve: serve}
}

func TestPodsyncModeServesFeedsFromTheBucket(t *testing.T) {
	s := newFakeS3(t, &fakeBucket{objects: map[string]string{"news.xml": "<rss>news</rss>", "podsync.opml": "<opml/>"}}, S3ServePodsync)

	for name, want := range map[string]string{"/news.xml": "<rss>news</rss>", "/podsync.opml": "<opml/>"} {
		f, err := s.Open(name)
		require.NoError(t, err, name)
		data, err := io.ReadAll(f)
		require.NoError(t, err)
		assert.Equal(t, want, string(data), name)
		info, err := f.Stat()
		require.NoError(t, err)
		assert.Equal(t, int64(len(want)), info.Size())
		assert.False(t, info.ModTime().IsZero(), "Last-Modified carries through for conditional requests")
	}

	_, err := s.Open("/missing.xml")
	assert.ErrorIs(t, err, os.ErrNotExist)
}

// Through http.FileServer, as the web server uses it: a feed is served, and a second request with
// If-Modified-Since gets 304.
func TestPodsyncModeFeedsWorkThroughFileServer(t *testing.T) {
	s := newFakeS3(t, &fakeBucket{objects: map[string]string{"news.xml": "<rss>news</rss>"}}, S3ServePodsync)
	handler := http.FileServer(s)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/news.xml", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "<rss>news</rss>", rec.Body.String())

	req := httptest.NewRequest(http.MethodGet, "/news.xml", nil)
	req.Header.Set("If-Modified-Since", rec.Header().Get("Last-Modified"))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotModified, rec.Code)
}

func TestPodsyncModeRedirectsEpisodesToSignedURLs(t *testing.T) {
	s := newFakeS3(t, &fakeBucket{objects: map[string]string{"shows/news/ep1.mp3": "audio"}}, S3ServePodsync)
	s.prefix = "shows"

	target, ok, err := s.RedirectURL("/news/ep1.mp3")
	require.NoError(t, err)
	require.True(t, ok)
	u, err := url.Parse(target)
	require.NoError(t, err)
	assert.Equal(t, "/podsync/shows/news/ep1.mp3", u.Path, "the key includes the prefix")
	assert.Equal(t, "3600", u.Query().Get("X-Amz-Expires"), "signed for one hour")
	assert.NotEmpty(t, u.Query().Get("X-Amz-Signature"))

	// The signed URL works on its own, with no other credentials, even though the bucket is private.
	resp, err := http.Get(target)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "audio", string(body))

	// Without the signature, the private bucket refuses the same object.
	u.RawQuery = ""
	plain, err := http.Get(u.String())
	require.NoError(t, err)
	defer func() { _ = plain.Body.Close() }()
	assert.Equal(t, http.StatusForbidden, plain.StatusCode)
}

func TestFeedsAreNotRedirectedAndEpisodesAreNotProxied(t *testing.T) {
	s := newFakeS3(t, &fakeBucket{objects: map[string]string{"news/ep1.mp3": "audio"}}, S3ServePodsync)

	_, ok, err := s.RedirectURL("/news.xml")
	require.NoError(t, err)
	assert.False(t, ok, "feeds are served by Podsync, not redirected")

	_, err = s.Open("/news/ep1.mp3")
	assert.ErrorIs(t, err, os.ErrNotExist, "episodes are redirected, never read through Podsync")
}

func TestBucketModeServesNothing(t *testing.T) {
	s := newFakeS3(t, &fakeBucket{objects: map[string]string{"news.xml": "<rss/>", "news/ep1.mp3": "audio"}}, S3ServeBucket)

	_, err := s.Open("/news.xml")
	assert.ErrorIs(t, err, os.ErrNotExist, "the bucket serves itself in bucket mode")
	_, ok, err := s.RedirectURL("/news/ep1.mp3")
	require.NoError(t, err)
	assert.False(t, ok)

	unset := newFakeS3(t, &fakeBucket{}, "")
	assert.False(t, unset.ServedByPodsync(), "bucket mode is the default")
}

func TestProbePublic(t *testing.T) {
	ctx := context.Background()

	public, checked, err := newFakeS3(t, &fakeBucket{objects: map[string]string{"news.xml": "x"}, public: true}, S3ServePodsync).ProbePublic(ctx)
	require.NoError(t, err)
	assert.True(t, checked)
	assert.True(t, public, "an anonymous request succeeded")

	public, checked, err = newFakeS3(t, &fakeBucket{objects: map[string]string{"news.xml": "x"}}, S3ServePodsync).ProbePublic(ctx)
	require.NoError(t, err)
	assert.True(t, checked)
	assert.False(t, public, "an anonymous request was refused")

	_, checked, err = newFakeS3(t, &fakeBucket{objects: map[string]string{}}, S3ServePodsync).ProbePublic(ctx)
	require.NoError(t, err)
	assert.False(t, checked, "an empty bucket has nothing to probe")
}
