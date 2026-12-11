package webui

import (
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func get(target string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.Handle("GET "+Prefix, Handler())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://admin.example.com"+target, nil))
	return rec
}

func TestAppPathsGetTheShell(t *testing.T) {
	for _, target := range []string{
		"/app/",
		"/app/feeds/abc",
		"/app/feeds/abc/",
		"/app/feeds/abc/episodes/e1",
		"/app/feeds/a%2Fb/episodes/e%201?tab=notes",
		"/app/feeds/news%2Edaily",
		"/app/nope",
	} {
		rec := get(target)
		require.Equal(t, http.StatusOK, rec.Code, target)
		assert.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"), target)
		assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"), target)
		assert.Equal(t, string(shell), rec.Body.String(), target)
	}
}

func TestMissingFilesAreNotTheShell(t *testing.T) {
	for _, target := range []string{
		"/app/x.js",
		"/app/components/missing.css",
		"/app/feeds/news.daily", // routes.js writes this ID as news%2Edaily
		"/app/routes_test.js",
		"/app/components/base_test.js",
		"/app/components/testing/dom.js",
		"/app/webui.go",
	} {
		rec := get(target)
		assert.Equal(t, http.StatusNotFound, rec.Code, target)
		assert.NotContains(t, rec.Body.String(), "<ps-app-shell>", target)
	}
}

func TestAssetsAreServed(t *testing.T) {
	for target, contentType := range map[string]string{
		"/app/app.js":             "text/javascript; charset=utf-8",
		"/app/components/base.js": "text/javascript; charset=utf-8",
		"/app/tokens.css":         "text/css; charset=utf-8",
	} {
		rec := get(target)
		require.Equal(t, http.StatusOK, rec.Code, target)
		assert.Equal(t, contentType, rec.Header().Get("Content-Type"), target)
		assert.NotEqual(t, string(shell), rec.Body.String(), target)
	}
}

var (
	pageAsset = regexp.MustCompile(`(?:href|src)="(/app/[^"]+)"`)
	jsImport  = regexp.MustCompile(`(?m)^import (?:[^"]+ from )?"(\./[^"]+)";`)
)

// Everything the shell page loads is served: its stylesheets, app.js, and every module app.js
// imports, followed through the whole import graph.
func TestTheShellLoadsOnlyServedFiles(t *testing.T) {
	queue := []string{}
	for _, m := range pageAsset.FindAllStringSubmatch(string(shell), -1) {
		queue = append(queue, m[1])
	}
	require.Contains(t, queue, "/app/app.js")
	seen := map[string]bool{}
	for len(queue) > 0 {
		target := queue[0]
		queue = queue[1:]
		if seen[target] {
			continue
		}
		seen[target] = true
		rec := get(target)
		require.Equal(t, http.StatusOK, rec.Code, target)
		for _, m := range jsImport.FindAllStringSubmatch(rec.Body.String(), -1) {
			queue = append(queue, path.Join(path.Dir(target), m[1]))
		}
	}
	assert.Contains(t, seen, "/app/router.js")
	assert.Contains(t, seen, "/app/components/section-nav.js")
	assert.Contains(t, seen, "/app/components/base.js")
}
