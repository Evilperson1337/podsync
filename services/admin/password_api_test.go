package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/session"
)

const newPassword = "a much longer passphrase"

// changePassword sends POST /api/v1/session/password as a browser would, with the cookie, if any.
func changePassword(srv *Server, cookie *http.Cookie, body string, csrf bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://admin.example.com"+passwordPath, strings.NewReader(body))
	req.RemoteAddr = "192.0.2.60:1"
	req.Header.Set("Content-Type", "application/json")
	if csrf {
		req.Header.Set(csrfHeader, "1")
		req.Header.Set("Origin", "http://admin.example.com")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serve(srv, req)
}

func passwordBody(current, next string) string {
	b, _ := json.Marshal(changePasswordRequest{CurrentPassword: current, NewPassword: next})
	return string(b)
}

// signedInAs reports who a cookie signs in as at GET /api/v1/session, or "" when it signs in nobody.
func signedInAs(t *testing.T, srv *Server, cookie *http.Cookie) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://admin.example.com"+sessionPath, nil)
	req.AddCookie(cookie)
	rec := serve(srv, req)
	if rec.Code != http.StatusOK {
		return ""
	}
	var body currentSession
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body.User
}

func passwordIs(t *testing.T, store *mgmtstore.Store, username, password string) bool {
	t.Helper()
	user, err := store.UserByName(context.Background(), username)
	require.NoError(t, err)
	return bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) == nil
}

func TestChangeOwnPasswordRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cookie func(*testing.T, *Server) *http.Cookie
		body   string
		csrf   bool
		status int
		kind   string
		field  string
	}{
		{name: "not signed in", body: passwordBody("s3cret", newPassword), csrf: true, status: http.StatusUnauthorized, kind: "unauthenticated"},
		{name: "no CSRF header", cookie: passwordSession, body: passwordBody("s3cret", newPassword), status: http.StatusForbidden, kind: "forbidden"},
		{name: "wrong current password", cookie: passwordSession, body: passwordBody("wrong", newPassword), csrf: true, status: http.StatusForbidden, kind: "forbidden"},
		{name: "missing current password", cookie: passwordSession, body: passwordBody("", newPassword), csrf: true, status: http.StatusUnprocessableEntity, kind: "invalid", field: "current_password"},
		{name: "new password too short", cookie: passwordSession, body: passwordBody("s3cret", "short"), csrf: true, status: http.StatusUnprocessableEntity, kind: "invalid", field: "new_password"},
		{name: "not JSON", cookie: passwordSession, body: "password=x", csrf: true, status: http.StatusUnprocessableEntity, kind: "invalid"},
		{
			name: "identity provider session for a local name", body: passwordBody("s3cret", newPassword), csrf: true, status: http.StatusConflict, kind: "conflict",
			cookie: func(t *testing.T, srv *Server) *http.Cookie { return startSession(t, srv, "ada", authz.MethodOIDC) },
		},
		{
			name: "session from before methods were recorded", body: passwordBody("s3cret", newPassword), csrf: true, status: http.StatusConflict, kind: "conflict",
			cookie: func(t *testing.T, srv *Server) *http.Cookie { return startSession(t, srv, "ada", authz.MethodUnknown) },
		},
		{
			name: "listener session", body: passwordBody("listen", newPassword), csrf: true, status: http.StatusForbidden, kind: "forbidden",
			cookie: func(t *testing.T, srv *Server) *http.Cookie {
				rec := httptest.NewRecorder()
				require.NoError(t, srv.opts.Sessions.Start(context.Background(), rec, "lin", authz.RoleListener, authz.MethodPassword))
				return rec.Result().Cookies()[0]
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, store := newSessionServer(t)
			var cookie *http.Cookie
			if tc.cookie != nil {
				cookie = tc.cookie(t, srv)
			}
			rec := changePassword(srv, cookie, tc.body, tc.csrf)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			var body struct {
				Error struct {
					Kind   string            `json:"kind"`
					Fields map[string]string `json:"fields"`
				} `json:"error"`
				CorrelationID string `json:"correlation_id"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tc.kind, body.Error.Kind)
			assert.NotEmpty(t, body.CorrelationID)
			if tc.field != "" {
				assert.Contains(t, body.Error.Fields, tc.field)
			}
			assert.True(t, passwordIs(t, store, "ada", "s3cret"), "nothing changed")
			assert.True(t, passwordIs(t, store, "lin", "listen"), "nothing changed")
			assert.Empty(t, rec.Result().Cookies(), "no new session")
			if cookie != nil {
				assert.NotEmpty(t, signedInAs(t, srv, cookie), "a refusal keeps the session")
			}
		})
	}
}

func TestBasicAndProxySignInCannotChangeAPassword(t *testing.T) {
	basic, store := newSessionServer(t)
	req := httptest.NewRequest(http.MethodPost, "http://admin.example.com"+passwordPath, strings.NewReader(passwordBody("basic-pw", newPassword)))
	req.Header.Set(csrfHeader, "1")
	req.Header.Set("Origin", "http://admin.example.com")
	req.SetBasicAuth("admin", "basic-pw")
	rec := serve(basic, req)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "managed elsewhere")
	assert.True(t, passwordIs(t, store, "ada", "s3cret"))

	proxied := proxyServerWithSessions(t, store)
	req = httptest.NewRequest(http.MethodPost, "http://admin.example.com"+passwordPath, strings.NewReader(passwordBody("s3cret", newPassword)))
	req.RemoteAddr = "10.1.2.3:4000"
	req.Header.Set("Remote-User", "ada")
	req.Header.Set(csrfHeader, "1")
	req.Header.Set("Origin", "http://admin.example.com")
	rec = serve(proxied, req)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "reverse proxy")
	assert.True(t, passwordIs(t, store, "ada", "s3cret"), "a proxy user named like a local account cannot change its password")
}

// proxyServerWithSessions is an admin server behind a trusted proxy that also offers session sign-in.
func proxyServerWithSessions(t *testing.T, store *mgmtstore.Store) *Server {
	t.Helper()
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	cfg := proxyConfig()
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	srv, err := New(Options{
		Config: cfg, Runtime: fakeRuntime{}, DB: database, Version: "test", Schema: &configschema.Schema{Type: "object"},
		Sessions: session.NewManager(store, session.AudienceAdmin), Users: StoreUsers{Store: store},
	})
	require.NoError(t, err)
	return srv
}

func TestChangeOwnPasswordEndsOtherSessionsAndKeepsThisBrowserSignedIn(t *testing.T) {
	srv, store := newSessionServer(t)
	here := passwordSession(t, srv)
	elsewhere := passwordSession(t, srv)
	require.NoError(t, store.CreateUser(context.Background(), "off-duty", hashOf(t, "off-duty-pw"), "administrator"))
	other := startSession(t, srv, "off-duty", authz.MethodPassword)

	// The body cannot name another account: the account is the session's.
	rec := changePassword(srv, here, `{"current_password":"s3cret","new_password":"`+newPassword+`","username":"lin"}`, true)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	assert.True(t, passwordIs(t, store, "ada", newPassword))
	assert.True(t, passwordIs(t, store, "lin", "listen"), "another account is untouched")

	var fresh *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "__Host-podsync-admin" {
			fresh = c
		}
	}
	require.NotNil(t, fresh, "this browser gets a new session in the same response")
	assert.True(t, fresh.Secure)
	assert.True(t, fresh.HttpOnly)
	assert.Equal(t, http.SameSiteStrictMode, fresh.SameSite)
	assert.Equal(t, "ada", signedInAs(t, srv, fresh))

	assert.Empty(t, signedInAs(t, srv, here), "the token from before the change is gone too")
	assert.Empty(t, signedInAs(t, srv, elsewhere), "every other session of the account ended")
	assert.Equal(t, "off-duty", signedInAs(t, srv, other), "other accounts stay signed in")

	rec, _ = signInAs(t, srv, "ada", "s3cret")
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "the old password no longer signs in")
	rec, cookie := signInAs(t, srv, "ada", newPassword)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.NotNil(t, cookie)
}

func TestWrongCurrentPasswordsLockTheAccountLikeSignIn(t *testing.T) {
	srv, store := newSessionServer(t)
	cookie := passwordSession(t, srv)
	for i := 0; i < 5; i++ {
		rec := changePassword(srv, cookie, passwordBody("wrong", newPassword), true)
		require.Equal(t, http.StatusForbidden, rec.Code)
	}
	rec := changePassword(srv, cookie, passwordBody("s3cret", newPassword), true)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "locked even with the right password")
	assert.Equal(t, "rate_limited", decodeError(t, rec).Error.Kind)
	assert.True(t, passwordIs(t, store, "ada", "s3cret"))

	rec, signedIn := signInAs(t, srv, "ada", "s3cret")
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "the same lock holds for sign-in")
	assert.Nil(t, signedIn)
	assert.Equal(t, "ada", signedInAs(t, srv, cookie), "the lock does not end the session")
}

func TestOneAddressCannotGuessAcrossAccounts(t *testing.T) {
	srv, _ := newSessionServer(t)
	for i := 0; i < 20; i++ {
		srv.auth.limiter.RecordAttempt("192.0.2.60")
	}
	rec := changePassword(srv, passwordSession(t, srv), passwordBody("s3cret", newPassword), true)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "the address limit applies as at sign-in")
}
