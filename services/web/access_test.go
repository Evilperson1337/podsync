package web

// Access decisions from docs/wayfinder/tickets/0013-phase-3-access-control.md: feed XML, OPML,
// enclosures, artwork, and health are public reads, so a session never changes their response;
// private_feed only asks directories not to index; and there are no subscriber credentials.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

func publicServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	write("news.xml", `<rss><channel><title>News</title></channel></rss>`)
	// A private feed: the block tag asks directories not to index it, and nothing more.
	write("hidden.xml", `<rss><channel><title>Hidden</title><itunes:block>Yes</itunes:block></channel></rss>`)
	write("podsync.opml", `<opml><body><outline text="News"/></body></opml>`)
	write("news/episode.mp3", "synthetic audio bytes")
	write("news.jpg", "synthetic image bytes")

	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	return New(Config{Port: 8080}, http.Dir(dir), database)
}

// withCredentials returns the same request as it would arrive from different callers.
func withCredentials(path string) map[string]*http.Request {
	anonymous := httptest.NewRequest(http.MethodGet, path, nil)
	listener := httptest.NewRequest(http.MethodGet, path, nil)
	listener.AddCookie(&http.Cookie{Name: "__Host-podsync-listener", Value: "some-session"})
	admin := httptest.NewRequest(http.MethodGet, path, nil)
	admin.AddCookie(&http.Cookie{Name: "__Host-podsync-admin", Value: "some-session"})
	basic := httptest.NewRequest(http.MethodGet, path, nil)
	basic.SetBasicAuth("admin", "anything")
	return map[string]*http.Request{"anonymous": anonymous, "listener session": listener, "admin session": admin, "basic credentials": basic}
}

func TestPublicReadsAreTheSameForEveryone(t *testing.T) {
	srv := publicServer(t)
	for _, path := range []string{"/news.xml", "/hidden.xml", "/podsync.opml", "/news/episode.mp3", "/news.jpg"} {
		var wantCode int
		var wantBody string
		for who, req := range withCredentials(path) {
			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, "%s for %s", path, who)
			if wantBody == "" {
				wantCode, wantBody = rec.Code, rec.Body.String()
				continue
			}
			assert.Equal(t, wantCode, rec.Code, "%s for %s", path, who)
			assert.Equal(t, wantBody, rec.Body.String(), "%s for %s", path, who)
		}
	}
}

func TestRetiredFeedKeepsItsPublishedAddress(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.Import(ctx, "config.toml", []mgmtstore.ImportedFeed{{ID: "news", Settings: `url = "https://example.com/news"`}}, ""))
	srv := publicServer(t)
	read := func(path string) string {
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, rec.Code)
		return rec.Body.String()
	}
	rss, media := read("/news.xml"), read("/news/episode.mp3")
	_, err = store.SetFeedRetired(ctx, "news", 1, true)
	require.NoError(t, err)
	require.Equal(t, rss, read("/news.xml"))
	require.Equal(t, media, read("/news/episode.mp3"))
}

func TestHealthIsPublic(t *testing.T) {
	srv := publicServer(t)
	for who, req := range withCredentials("/health") {
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code, who)
	}
}

// private_feed changes the feed's content, not who may read it.
func TestPrivateFeedNeedsNoSignIn(t *testing.T) {
	srv := publicServer(t)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hidden.xml", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "<itunes:block>Yes</itunes:block>")
}

// There are no subscriber credentials, and the listener's personal routes do not exist here yet.
func TestNoCredentialOrPersonalRoutes(t *testing.T) {
	srv := publicServer(t)
	for _, path := range []string{"/api/v1/me/subscriptions", "/api/v1/me/playback", "/api/v1/subscriptions/credentials", "/news.xml?token=anything"} {
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if path == "/news.xml?token=anything" {
			assert.Equal(t, http.StatusOK, rec.Code, "a token in the URL is ignored, not required")
			continue
		}
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
	}
}

// AUTH-02: an enclosure answers a range request with only the bytes asked for, the same for every
// caller, so players can seek without credentials.
func TestEnclosureRangeRequestsAreServedPartially(t *testing.T) {
	srv := publicServer(t)
	for who, req := range withCredentials("/news/episode.mp3") {
		req.Header.Set("Range", "bytes=0-8")
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusPartialContent, rec.Code, who)
		assert.Equal(t, "bytes 0-8/21", rec.Header().Get("Content-Range"), who)
		assert.Equal(t, "synthetic", rec.Body.String(), who)
	}
	req := httptest.NewRequest(http.MethodGet, "/news/episode.mp3", nil)
	req.Header.Set("Range", "bytes=100-200")
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusRequestedRangeNotSatisfiable, rec.Code, "a range past the end is refused")
}
