package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/oidcauth"
	"github.com/mxpv/podsync/pkg/oidcauth/oidctest"
	"github.com/mxpv/podsync/pkg/session"
)

const adminHost = "http://admin.example.com"

func newOIDCServer(t *testing.T, p *oidctest.Provider) *Server {
	t.Helper()
	store, _, err := mgmtstore.Open(context.Background(), filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	cfg := Config{Enabled: true, Auth: AuthPassword, PasswordHash: hashOf(t, "basic-pw")}
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	srv, err := New(Options{
		Config:   cfg,
		Schema:   &configschema.Schema{Type: "object"},
		Sessions: session.NewManager(store, session.AudienceAdmin),
		Users:    StoreUsers{Store: store},
		OIDC: oidcauth.New(oidcauth.Config{
			IssuerURL:    p.Issuer(),
			ClientID:     p.ClientID,
			ClientSecret: p.ClientSecret,
			RedirectURL:  adminHost + oidcReturnPath,
			HTTPClient:   p.Server.Client(),
		}),
		Groups: authz.GroupMapping{Administrators: []string{"podsync-admins"}, Listeners: []string{"family"}},
	})
	require.NoError(t, err)
	return srv
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// startSignIn begins a sign-in and returns the provider URL and the flow cookie.
func startSignIn(t *testing.T, srv *Server) (string, *http.Cookie) {
	t.Helper()
	rec := serve(srv, httptest.NewRequest(http.MethodGet, adminHost+oidcLoginPath, nil))
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	flow := cookieNamed(rec, oidcFlowCookie)
	require.NotNil(t, flow)
	return rec.Header().Get("Location"), flow
}

// returnTo sends the browser back from the provider to the callback.
func returnTo(srv *Server, callback string, flow *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, callback, nil)
	if flow != nil {
		req.AddCookie(flow)
	}
	return serve(srv, req)
}

func TestOIDCSignInGivesAnAdministratorASession(t *testing.T) {
	p := oidctest.New(t)
	srv := newOIDCServer(t, p)

	authURL, flow := startSignIn(t, srv)
	assert.True(t, flow.Secure)
	assert.True(t, flow.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, flow.SameSite, "Lax, so the cookie survives the provider's redirect back")

	rec := returnTo(srv, p.SignIn(t, authURL, oidctest.User{Subject: "s1", Username: "ada", Groups: []string{"podsync-admins"}}), flow)
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	assert.Equal(t, "/", rec.Header().Get("Location"))
	sessionCookie := cookieNamed(rec, "__Host-podsync-admin")
	require.NotNil(t, sessionCookie)
	cleared := cookieNamed(rec, oidcFlowCookie)
	require.NotNil(t, cleared)
	assert.Less(t, cleared.MaxAge, 0, "the flow cookie is used once")

	me := httptest.NewRequest(http.MethodGet, adminHost+"/api/me", nil)
	me.AddCookie(sessionCookie)
	meRec := serve(srv, me)
	require.Equal(t, http.StatusOK, meRec.Code)
	assert.Contains(t, meRec.Body.String(), `"user":"ada"`)
}

func TestOIDCSignInRefusesWhoIsNotAnAdministrator(t *testing.T) {
	for name, groups := range map[string][]string{"listener group": {"family"}, "no listed group": {"strangers"}, "no groups": nil} {
		p := oidctest.New(t)
		srv := newOIDCServer(t, p)
		authURL, flow := startSignIn(t, srv)
		rec := returnTo(srv, p.SignIn(t, authURL, oidctest.User{Subject: "s2", Username: "lin", Groups: groups}), flow)
		assert.Equal(t, http.StatusForbidden, rec.Code, name)
		assert.Nil(t, cookieNamed(rec, "__Host-podsync-admin"), name)
	}
}

func TestOIDCCallbackRefusesAForgedOrMissingFlow(t *testing.T) {
	p := oidctest.New(t)
	srv := newOIDCServer(t, p)
	ada := oidctest.User{Subject: "s1", Username: "ada", Groups: []string{"podsync-admins"}}

	// Wrong state: the callback is not the one this browser started.
	authURL, flow := startSignIn(t, srv)
	callback, err := url.Parse(p.SignIn(t, authURL, ada))
	require.NoError(t, err)
	q := callback.Query()
	q.Set("state", "forged")
	callback.RawQuery = q.Encode()
	assert.Equal(t, http.StatusUnauthorized, returnTo(srv, callback.String(), flow).Code, "wrong state")

	// No flow cookie: the sign-in was started somewhere else.
	authURL, _ = startSignIn(t, srv)
	assert.Equal(t, http.StatusUnauthorized, returnTo(srv, p.SignIn(t, authURL, ada), nil).Code, "no flow cookie")

	// A flow from a different sign-in does not fit this callback.
	authURL, _ = startSignIn(t, srv)
	_, otherFlow := startSignIn(t, srv)
	assert.Equal(t, http.StatusUnauthorized, returnTo(srv, p.SignIn(t, authURL, ada), otherFlow).Code, "another sign-in's flow")
}

func TestOIDCCallbackRefusesABadToken(t *testing.T) {
	p := oidctest.New(t)
	srv := newOIDCServer(t, p)
	p.WrongAudience = true
	authURL, flow := startSignIn(t, srv)
	rec := returnTo(srv, p.SignIn(t, authURL, oidctest.User{Subject: "s1", Username: "ada", Groups: []string{"podsync-admins"}}), flow)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Nil(t, cookieNamed(rec, "__Host-podsync-admin"))
}

func TestOIDCCallbackReportsAProviderRefusal(t *testing.T) {
	p := oidctest.New(t)
	srv := newOIDCServer(t, p)
	_, flow := startSignIn(t, srv)
	rec := returnTo(srv, adminHost+oidcReturnPath+"?error=access_denied&state=x", flow)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestOIDCLoginReportsAnUnreachableProvider(t *testing.T) {
	p := oidctest.New(t)
	srv := newOIDCServer(t, p)
	p.Server.Close()
	rec := serve(srv, httptest.NewRequest(http.MethodGet, adminHost+oidcLoginPath, nil))
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Contains(t, rec.Body.String(), "local accounts still work")
}
