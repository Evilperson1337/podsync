package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

func localPublicServerWithUnpublished(t *testing.T) (*Server, string, string) {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "data")
	require.NoError(t, os.MkdirAll(root, 0o755))
	write := func(name, content string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	write("news.xml", `<rss><channel><title>News</title></channel></rss>`)
	write("other.xml", `<rss><channel><title>Other</title></channel></rss>`)
	write("podsync.opml", `<?xml version="1.0" encoding="UTF-8"?>
<opml version="1.0">
	<head><title>Podsync feeds</title></head>
	<body>
		<outline text="News" type="rss" xmlUrl="https://pods.example/news.xml" title="News"></outline>
		<outline text="Other" type="rss" xmlUrl="https://pods.example/other.xml" title="Other"></outline>
	</body>
</opml>`)
	write("news/e1.mp3", "synthetic news audio")
	write("other/o1.mp3", "synthetic other audio")
	write("podsync.opml.tmp-123", "STAGED-OPML-MARKER news.xml")
	write("news.xml.tmp-123", "STAGED-NEWS-RSS-MARKER")
	write("other.xml.tmp-456", "STAGED-OTHER-RSS-MARKER")
	write("news/e1.mp3.tmp-789", "STAGED-NEWS-MEDIA-MARKER")
	write("other/o1.mp3.part", "PARTIAL-MEDIA-MARKER")
	secret := filepath.Join(parent, "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("OUTSIDE-SECRET-MARKER"), 0o600))

	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.Import(ctx, "config.toml", []mgmtstore.ImportedFeed{
		{ID: "news", Settings: `url = "https://example.com/news"`},
		{ID: "other", Settings: `url = "https://example.com/other"`},
	}, ""))
	_, err = store.ApplyFeedActionWithPreference(ctx, "news", 1, mgmtstore.ActionUnpublish, true)
	require.NoError(t, err)

	storage, err := fs.NewLocal(root, false)
	require.NoError(t, err)
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	srv := New(Config{Port: 8080}, storage, database)
	srv.SetLifecycleReader(store)
	return srv, root, secret
}

func getPublic(srv *Server, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestPublicLocalStorageRefusesUnpublishedDirectoriesStagedAndTraversal(t *testing.T) {
	srv, root, secret := localPublicServerWithUnpublished(t)

	refused := []string{
		"/",
		"/news/",
		"/news",
		"/news.xml",
		"/news/e1.mp3",
		"/other/",
		"/podsync.opml.tmp-123",
		"/news.xml.tmp-123",
		"/other.xml.tmp-456",
		"/news/e1.mp3.tmp-789",
		"/other/o1.mp3.part",
		"/news%5C..%5C..%5Csecret.txt",
		"/..%5Csecret.txt",
		`/news\..\..\secret.txt`,
		"/../secret.txt",
		"/news/../news.xml",
		"/news%2F..%2Fnews.xml",
		"/news%5C..%5C..%5Cpodsync.opml",
	}
	for _, path := range refused {
		rec := getPublic(srv, path)
		assert.Contains(t, []int{http.StatusNotFound, http.StatusForbidden}, rec.Code, path)
		body := rec.Body.String()
		for _, marker := range []string{
			"News", "news.xml", "e1.mp3", "synthetic news audio", "STAGED-", "PARTIAL-MEDIA-MARKER",
			"OUTSIDE-SECRET-MARKER", "podsync.opml", "directory listing",
		} {
			assert.NotContains(t, body, marker, "%s must not reveal %q", path, marker)
		}
	}

	for path, want := range map[string]string{
		"/other.xml":    "<title>Other</title>",
		"/other/o1.mp3": "synthetic other audio",
	} {
		rec := getPublic(srv, path)
		require.Equal(t, http.StatusOK, rec.Code, path)
		assert.Contains(t, rec.Body.String(), want, path)
	}

	rec := getPublic(srv, "/podsync.opml")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "news.xml", "OPML excludes the unpublished feed")
	assert.Contains(t, rec.Body.String(), "other.xml", "OPML keeps published feeds")
	assert.True(t, strings.HasPrefix(rec.Body.String(), `<?xml`))

	data, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, "OUTSIDE-SECRET-MARKER", string(data))
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	assert.NotEmpty(t, entries)
}

func TestPublicLocalStorageNeverServesDirectoryListings(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "show"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "show", "e1.mp3"), []byte("audio"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("root-index"), 0o644))
	srv := New(Config{Port: 8080}, http.Dir(dir), nil)

	for _, path := range []string{"/", "/show", "/show/", "/index.html/"} {
		rec := getPublic(srv, path)
		assert.Contains(t, []int{http.StatusNotFound, http.StatusForbidden}, rec.Code, path)
		assert.NotContains(t, rec.Body.String(), "e1.mp3", path)
		assert.NotContains(t, rec.Body.String(), "root-index", path)
	}
	rec := getPublic(srv, "/show/e1.mp3")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "audio", rec.Body.String())
}

func TestPublicWebUIStillServesEmbeddedPage(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	dir := t.TempDir()
	storage, err := fs.NewLocal(dir, true)
	require.NoError(t, err)
	srv := New(Config{Port: 8080, WebUIEnabled: true}, storage, nil)

	for _, path := range []string{"/", "/index.html"} {
		rec := getPublic(srv, path)
		require.Equal(t, http.StatusOK, rec.Code, path)
		assert.Contains(t, rec.Body.String(), "<title>Podsync</title>", path)
		assert.NotEqual(t, "root-index", rec.Body.String())
	}
	// The storage root is still never listed, and a root index.html is not served when the
	// embedded web UI is disabled.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("root-index"), 0o644))
	plain := New(Config{Port: 8080}, storage, nil)
	rec := getPublic(plain, "/")
	assert.Contains(t, []int{http.StatusNotFound, http.StatusForbidden}, rec.Code)
	assert.NotContains(t, rec.Body.String(), "root-index")
}
