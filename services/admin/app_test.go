package admin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
)

// The server returns the new interface's shell for app paths only: never for the API, feeds,
// OPML, enclosures or artwork, and never for a missing script.
func TestShellOnlyForAppPaths(t *testing.T) {
	srv, signIn := fullServer(t, &fakeSignatureJobs{})
	admin := signIn(authz.RoleAdministrator)

	for _, tc := range []struct {
		path  string
		code  int
		shell bool
	}{
		{"/api/me", http.StatusOK, false},
		{"/feed.xml", http.StatusNotFound, false},
		{"/podsync.opml", http.StatusNotFound, false},
		{"/feed/ep.mp3", http.StatusNotFound, false},
		{"/feed/ep.jpg", http.StatusNotFound, false},
		{"/app/x.js", http.StatusNotFound, false},
		{"/app/", http.StatusOK, true},
		{"/app/feeds/abc", http.StatusOK, true},
		{"/app/feeds/abc/episodes/e1", http.StatusOK, true},
		{"/app/publishing", http.StatusOK, true},
		{"/app/publishing/abc", http.StatusOK, true},
		{"/app/components/base.js", http.StatusOK, false},
		{"/app/components/base_test.js", http.StatusNotFound, false},
		{"/app/components/testing/dom.js", http.StatusNotFound, false},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://admin.example.com"+tc.path, nil)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*")
		req.AddCookie(admin)
		rec := serve(srv, req)
		assert.Equal(t, tc.code, rec.Code, tc.path)
		assert.Equal(t, tc.shell, isShell(rec), tc.path)
		if tc.shell {
			assert.Contains(t, rec.Header().Get("Content-Security-Policy"), "default-src 'self'", tc.path)
		}
	}
}

// The mux adds the trailing slash itself, keeping the query, behind the same authorization.
func TestAppRedirectsToItsTrailingSlash(t *testing.T) {
	srv, signIn := fullServer(t, &fakeSignatureJobs{})
	req := httptest.NewRequest(http.MethodGet, "http://admin.example.com/app?x=1", nil)
	req.AddCookie(signIn(authz.RoleAdministrator))
	rec := serve(srv, req)
	assert.Equal(t, http.StatusTemporaryRedirect, rec.Code)
	assert.Equal(t, "/app/?x=1", rec.Header().Get("Location"))
}

func TestAppNeedsAnAdministrator(t *testing.T) {
	srv, signIn := fullServer(t, &fakeSignatureJobs{})
	require.Contains(t, srv.routes, "GET /app/", "TestEveryAdminRouteIsAuthorized covers every registered route")

	browser := httptest.NewRequest(http.MethodGet, "http://admin.example.com/app/feeds/abc", nil)
	browser.Header.Set("Accept", "text/html")
	rec := serve(srv, browser)
	require.Equal(t, http.StatusSeeOther, rec.Code, "a browser without credentials is sent to sign in")
	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, loginPage, location.Path)
	assert.Equal(t, "/app/feeds/abc", location.Query().Get("next"))

	listener := httptest.NewRequest(http.MethodGet, "http://admin.example.com/app/feeds/abc", nil)
	listener.Header.Set("Accept", "text/html")
	listener.AddCookie(signIn(authz.RoleListener))
	rec = serve(srv, listener)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.False(t, isShell(rec))
}

func isShell(rec *httptest.ResponseRecorder) bool {
	return rec.Code == http.StatusOK && rec.Header().Get("Content-Type") == "text/html; charset=utf-8" &&
		rec.Header().Get("Cache-Control") == "no-cache" &&
		strings.Contains(rec.Body.String(), "<ps-app-shell>")
}
