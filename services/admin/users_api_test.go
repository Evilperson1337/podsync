package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// adminCall makes an admin API request with a session cookie.
func adminCall(srv *Server, cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://admin.example.com"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set(csrfHeader, "1")
		req.Header.Set("Origin", "http://admin.example.com")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serve(srv, req)
}

// usersServer is the session server with a recovery administrator, signed in as ada.
func usersServer(t *testing.T) (*Server, *mgmtstore.Store, *http.Cookie) {
	t.Helper()
	srv, store := newSessionServer(t)
	_, err := store.EnsureRecoveryAdmin(context.Background(), "root", hashOf(t, "recovery-password"))
	require.NoError(t, err)
	_, cookie := signInAs(t, srv, "ada", "s3cret")
	require.NotNil(t, cookie)
	return srv, store, cookie
}

func TestListUsersNeverSendsHashes(t *testing.T) {
	srv, _, cookie := usersServer(t)
	rec := adminCall(srv, cookie, http.MethodGet, "/api/v1/users", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "$2a$", "no password hash leaves the server")
	assert.NotContains(t, rec.Body.String(), "password")

	var users []userView
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &users))
	byName := map[string]userView{}
	for _, u := range users {
		byName[u.Username] = u
	}
	assert.Equal(t, userView{Username: "root", Role: authz.RoleAdministrator, Recovery: true}, byName["root"])
	assert.Equal(t, userView{Username: "off", Role: authz.RoleAdministrator, Disabled: true}, byName["off"])
	assert.Equal(t, authz.RoleListener, byName["lin"].Role)
}

func TestCreateUserThenSignIn(t *testing.T) {
	srv, _, cookie := usersServer(t)
	rec := adminCall(srv, cookie, http.MethodPost, "/api/v1/users", `{"username":"new-admin","password":"a-long-password","role":"administrator"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	rec, newCookie := signInAs(t, srv, "new-admin", "a-long-password")
	assert.Equal(t, http.StatusOK, rec.Code, "the new account can sign in")
	assert.NotNil(t, newCookie)
}

func TestCreateUserValidation(t *testing.T) {
	srv, _, cookie := usersServer(t)
	cases := map[string]struct {
		body   string
		status int
		field  string
	}{
		"short password": {`{"username":"x1","password":"short","role":"listener"}`, http.StatusUnprocessableEntity, "password"},
		"unknown role":   {`{"username":"x2","password":"a-long-password","role":"owner"}`, http.StatusUnprocessableEntity, "role"},
		"bad username":   {`{"username":"has space","password":"a-long-password","role":"listener"}`, http.StatusUnprocessableEntity, "username"},
		"taken username": {`{"username":"lin","password":"a-long-password","role":"listener"}`, http.StatusConflict, ""},
		"not JSON":       {`nope`, http.StatusUnprocessableEntity, ""},
	}
	for name, c := range cases {
		rec := adminCall(srv, cookie, http.MethodPost, "/api/v1/users", c.body)
		assert.Equal(t, c.status, rec.Code, name)
		if c.field != "" {
			var body struct {
				Error apierror.Error `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), name)
			assert.Contains(t, body.Error.Fields, c.field, name)
		}
	}
}

func TestDisableEndsSessionsAndBlocksSignIn(t *testing.T) {
	srv, store, adminCookie := usersServer(t)
	require.NoError(t, store.CreateUser(context.Background(), "bob", hashOf(t, "bob-password-1"), "administrator"))
	_, bobCookie := signInAs(t, srv, "bob", "bob-password-1")
	require.NotNil(t, bobCookie)

	rec := adminCall(srv, adminCookie, http.MethodPost, "/api/v1/users/bob/disable", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	assert.Equal(t, http.StatusUnauthorized, adminCall(srv, bobCookie, http.MethodGet, "/api/me", "").Code, "bob's existing session ended")
	rec, cookie := signInAs(t, srv, "bob", "bob-password-1")
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "a disabled account cannot sign in")
	assert.Nil(t, cookie)

	rec = adminCall(srv, adminCookie, http.MethodPost, "/api/v1/users/bob/enable", "")
	require.Equal(t, http.StatusOK, rec.Code)
	rec, _ = signInAs(t, srv, "bob", "bob-password-1")
	assert.Equal(t, http.StatusOK, rec.Code, "re-enabled, bob can sign in again")
}

func TestDisabledAccountSessionRowBypassingEndSessionsIsRefused(t *testing.T) {
	srv, _, adminCookie := usersServer(t)
	// "off" is disabled in newSessionServer; start a session directly so no EndSessions runs.
	offCookie := startSession(t, srv, "off", authz.MethodPassword)
	require.NotNil(t, offCookie)
	assert.Equal(t, http.StatusUnauthorized, adminCall(srv, offCookie, http.MethodGet, "/api/me", "").Code,
		"session validation refuses a disabled account even when its session row survives")
	assert.Equal(t, http.StatusOK, adminCall(srv, adminCookie, http.MethodGet, "/api/me", "").Code)
}

func TestRecoveryAdministratorCannotBeDisabled(t *testing.T) {
	srv, _, cookie := usersServer(t)
	rec := adminCall(srv, cookie, http.MethodPost, "/api/v1/users/root/disable", "")
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	rec, _ = signInAs(t, srv, "root", "recovery-password")
	assert.Equal(t, http.StatusOK, rec.Code, "the recovery administrator still signs in")
}

func TestResetPasswordEndsSessions(t *testing.T) {
	srv, store, adminCookie := usersServer(t)
	require.NoError(t, store.CreateUser(context.Background(), "bob", hashOf(t, "bob-password-1"), "administrator"))
	_, bobCookie := signInAs(t, srv, "bob", "bob-password-1")

	assert.Equal(t, http.StatusUnprocessableEntity, adminCall(srv, adminCookie, http.MethodPost, "/api/v1/users/bob/password", `{"password":"short"}`).Code)
	rec := adminCall(srv, adminCookie, http.MethodPost, "/api/v1/users/bob/password", `{"password":"bob-password-2"}`)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	assert.Equal(t, http.StatusUnauthorized, adminCall(srv, bobCookie, http.MethodGet, "/api/me", "").Code, "the old session ended")
	rec, _ = signInAs(t, srv, "bob", "bob-password-1")
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "the old password no longer works")
	rec, _ = signInAs(t, srv, "bob", "bob-password-2")
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestUnknownUserIs404(t *testing.T) {
	srv, _, cookie := usersServer(t)
	for _, path := range []string{"/api/v1/users/nobody/disable", "/api/v1/users/nobody/enable", "/api/v1/users/nobody/password"} {
		assert.Equal(t, http.StatusNotFound, adminCall(srv, cookie, http.MethodPost, path, `{"password":"a-long-password"}`).Code, path)
	}
}

func TestGroupMappingIsReadOnly(t *testing.T) {
	srv, _, cookie := usersServer(t)
	srv.opts.Groups = authz.GroupMapping{Administrators: []string{"podsync-admins"}}
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)

	rec := adminCall(rebuilt, cookie, http.MethodGet, "/api/v1/access", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var view accessView
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &view))
	assert.Equal(t, []string{"podsync-admins"}, view.AdministratorGroups)
	assert.Equal(t, []string{}, view.ListenerGroups)

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		assert.Equal(t, http.StatusMethodNotAllowed, adminCall(rebuilt, cookie, method, "/api/v1/access", `{}`).Code, "no way to change the mapping: %s", method)
	}
}

func TestBrowserWithoutCredentialsIsSentToSignIn(t *testing.T) {
	srv, _ := newSessionServer(t)
	page := httptest.NewRequest(http.MethodGet, "http://admin.example.com/", nil)
	page.Header.Set("Accept", "text/html,application/xhtml+xml")
	rec := serve(srv, page)
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, loginPage, rec.Header().Get("Location"))

	// API calls keep their typed 401, so scripts and the UI are not redirected.
	api := httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil)
	api.Header.Set("Accept", "application/json")
	assert.Equal(t, http.StatusUnauthorized, serve(srv, api).Code)

	// A browser that sends Basic credentials still gets in with them.
	basic := httptest.NewRequest(http.MethodGet, "http://admin.example.com/", nil)
	basic.Header.Set("Accept", "text/html")
	basic.SetBasicAuth("admin", "basic-pw")
	assert.Equal(t, http.StatusOK, serve(srv, basic).Code)
}

func TestSignInPageIsPublic(t *testing.T) {
	srv, _ := newSessionServer(t)
	for _, path := range []string{"/login.html", "/login.js", "/app.css", "/api/v1/session/methods"} {
		rec := serve(srv, httptest.NewRequest(http.MethodGet, "http://admin.example.com"+path, nil))
		assert.Equal(t, http.StatusOK, rec.Code, path)
	}
	// Everything else still needs sign-in.
	for _, path := range []string{"/index.html", "/app.js", "/users.js"} {
		rec := serve(srv, httptest.NewRequest(http.MethodGet, "http://admin.example.com"+path, nil))
		assert.Equal(t, http.StatusUnauthorized, rec.Code, path)
	}
	rec := serve(srv, httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/v1/session/methods", nil))
	assert.JSONEq(t, `{"password":true,"oidc":false}`, rec.Body.String())
}

// A deep link survives sign-in: the redirect carries the page asked for, path and query intact.
func TestSignInRedirectCarriesTheDeepLink(t *testing.T) {
	srv, _ := newSessionServer(t)
	page := httptest.NewRequest(http.MethodGet, "http://admin.example.com/app/feeds/a%2Fb/episodes/e%201?tab=notes", nil)
	page.Header.Set("Accept", "text/html")
	rec := serve(srv, page)
	require.Equal(t, http.StatusSeeOther, rec.Code)
	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, loginPage, location.Path)
	assert.Equal(t, "/app/feeds/a%2Fb/episodes/e%201?tab=notes", location.Query().Get("next"))
}
