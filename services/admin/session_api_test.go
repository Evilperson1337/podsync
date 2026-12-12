package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/session"
)

func hashOf(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	return string(hash)
}

// newSessionServer is an admin server in password mode with session sign-in, and its store.
func newSessionServer(t *testing.T) (*Server, *mgmtstore.Store) {
	t.Helper()
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.CreateUser(ctx, "ada", hashOf(t, "s3cret"), "administrator"))
	require.NoError(t, store.CreateUser(ctx, "lin", hashOf(t, "listen"), "listener"))
	require.NoError(t, store.CreateUser(ctx, "off", hashOf(t, "gone"), "administrator"))
	require.NoError(t, store.SetUserDisabled(ctx, "off", true))

	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	cfg := Config{Enabled: true, Auth: AuthPassword, PasswordHash: hashOf(t, "basic-pw")}
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	srv, err := New(Options{
		Config: cfg, Runtime: fakeRuntime{}, DB: database, Version: "test", Schema: &configschema.Schema{Type: "object"},
		Sessions: session.NewManager(store, session.AudienceAdmin),
		Users:    StoreUsers{Store: store},
	})
	require.NoError(t, err)
	return srv, store
}

func sessionRequest(method, body, remote string, csrf bool) *http.Request {
	req := httptest.NewRequest(method, "http://admin.example.com"+sessionPath, strings.NewReader(body))
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")
	if csrf {
		req.Header.Set(csrfHeader, "1")
		req.Header.Set("Origin", "http://admin.example.com")
	}
	return req
}

func signInAs(t *testing.T, srv *Server, username, password string) (*httptest.ResponseRecorder, *http.Cookie) {
	t.Helper()
	rec := serve(srv, sessionRequest(http.MethodPost, `{"username":"`+username+`","password":"`+password+`"}`, "192.0.2.50:1", true))
	for _, c := range rec.Result().Cookies() {
		if c.Name == "__Host-podsync-admin" {
			return rec, c
		}
	}
	return rec, nil
}

type errorBody struct {
	Error struct {
		Kind string `json:"kind"`
	} `json:"error"`
	CorrelationID string `json:"correlation_id"`
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var b errorBody
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &b), rec.Body.String())
	return b
}

func TestSessionSignInLetsAnAdministratorIn(t *testing.T) {
	srv, _ := newSessionServer(t)
	rec, cookie := signInAs(t, srv, "ada", "s3cret")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, cookie)

	// The session alone is enough: no Basic credentials on this request.
	me := httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil)
	me.AddCookie(cookie)
	meRec := serve(srv, me)
	require.Equal(t, http.StatusOK, meRec.Code)
	assert.Contains(t, meRec.Body.String(), `"user":"ada"`)
	assert.Contains(t, meRec.Body.String(), `"session_login":true`)
}

func TestSessionSignInRefusals(t *testing.T) {
	srv, _ := newSessionServer(t)

	rec, cookie := signInAs(t, srv, "ada", "wrong")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Nil(t, cookie)
	b := decodeError(t, rec)
	assert.Equal(t, "unauthenticated", b.Error.Kind)
	assert.NotEmpty(t, b.CorrelationID)

	rec, _ = signInAs(t, srv, "nobody", "s3cret")
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "an unknown account looks like a wrong password")

	rec, _ = signInAs(t, srv, "off", "gone")
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "a disabled account cannot sign in")

	rec, cookie = signInAs(t, srv, "lin", "listen")
	assert.Equal(t, http.StatusForbidden, rec.Code, "a listener cannot use the admin interface")
	assert.Nil(t, cookie)
}

func TestSessionSignInNeedsTheCSRFHeader(t *testing.T) {
	srv, _ := newSessionServer(t)
	rec := serve(srv, sessionRequest(http.MethodPost, `{"username":"ada","password":"s3cret"}`, "192.0.2.50:1", false))
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestSessionSignInLocksAfterFiveFailures(t *testing.T) {
	srv, _ := newSessionServer(t)
	for i := 0; i < 5; i++ {
		rec, _ := signInAs(t, srv, "ada", "wrong")
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	}
	rec, cookie := signInAs(t, srv, "ada", "s3cret")
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "locked even with the right password")
	assert.Equal(t, "rate_limited", decodeError(t, rec).Error.Kind)
	assert.Nil(t, cookie)
}

func TestSessionSignOutEndsTheSession(t *testing.T) {
	srv, _ := newSessionServer(t)
	_, cookie := signInAs(t, srv, "ada", "s3cret")
	require.NotNil(t, cookie)

	out := sessionRequest(http.MethodDelete, "", "192.0.2.50:1", true)
	out.AddCookie(cookie)
	assert.Equal(t, http.StatusNoContent, serve(srv, out).Code)

	current := httptest.NewRequest(http.MethodGet, "http://admin.example.com"+sessionPath, nil)
	current.AddCookie(cookie)
	assert.Equal(t, http.StatusUnauthorized, serve(srv, current).Code, "the old cookie no longer signs anyone in")

	me := httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil)
	me.AddCookie(cookie)
	assert.Equal(t, http.StatusUnauthorized, serve(srv, me).Code)
}

func TestBasicAuthStillWorksAlongsideSessions(t *testing.T) {
	srv, _ := newSessionServer(t)
	req := httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil)
	req.SetBasicAuth("admin", "basic-pw")
	assert.Equal(t, http.StatusOK, serve(srv, req).Code)
}

func TestNoSessionSignInWithoutAStore(t *testing.T) {
	srv, _ := newTestServer(t, Config{Enabled: true, Auth: AuthPassword, PasswordHash: passwordHash(t, "pw")}, nil)
	req := httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil)
	req.SetBasicAuth("admin", "pw")
	rec := serve(srv, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"session_login":false`)
}

// startSession signs username in directly, as the identity provider or an older Podsync would.
func startSession(t *testing.T, srv *Server, username string, method authz.Method) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	require.NoError(t, srv.opts.Sessions.Start(context.Background(), rec, username, authz.RoleAdministrator, method))
	return rec.Result().Cookies()[0]
}

func passwordSession(t *testing.T, srv *Server) *http.Cookie {
	t.Helper()
	_, cookie := signInAs(t, srv, "ada", "s3cret")
	require.NotNil(t, cookie)
	return cookie
}

func TestSessionReportsHowAndUntilWhen(t *testing.T) {
	srv, _ := newSessionServer(t)
	before := time.Now().UTC().Add(-time.Second)
	cookie := passwordSession(t, srv)

	req := httptest.NewRequest(http.MethodGet, "http://admin.example.com"+sessionPath, nil)
	req.AddCookie(cookie)
	rec := serve(srv, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var body currentSession
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "ada", body.User)
	assert.Equal(t, authz.RoleAdministrator, body.Role)
	assert.Equal(t, authz.MethodPassword, body.Method)
	assert.True(t, body.StartedAt.After(before))
	assert.Equal(t, body.StartedAt.Add(session.AbsoluteTimeout), body.ExpiresAt)
	assert.Equal(t, 1800, body.IdleTimeoutSeconds)
}

func TestMeReportsHowTheRequestSignedIn(t *testing.T) {
	srv, _ := newSessionServer(t)
	me := func(prepare func(*http.Request)) string {
		req := httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil)
		prepare(req)
		rec := serve(srv, req)
		require.Equal(t, http.StatusOK, rec.Code)
		var body struct {
			AuthMethod string `json:"auth_method"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return body.AuthMethod
	}
	cookie := passwordSession(t, srv)
	oidc := startSession(t, srv, "sso-user", authz.MethodOIDC)
	assert.Equal(t, "password", me(func(r *http.Request) { r.AddCookie(cookie) }))
	assert.Equal(t, "oidc", me(func(r *http.Request) { r.AddCookie(oidc) }))
	assert.Equal(t, "basic", me(func(r *http.Request) { r.SetBasicAuth("admin", "basic-pw") }))
}
