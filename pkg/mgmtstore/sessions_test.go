package mgmtstore

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/session"
)

// The SQLite store works end to end behind session.Manager.
func TestSessionsThroughTheStore(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	m := session.NewManager(s, session.AudienceAdmin)

	rec := httptest.NewRecorder()
	require.NoError(t, m.Start(ctx, rec, "ada", authz.RoleAdministrator, authz.MethodOIDC))
	cookie := rec.Result().Cookies()[0]
	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.AddCookie(cookie)
		return r
	}

	p, err := m.Principal(ctx, request())
	require.NoError(t, err)
	assert.Equal(t, authz.Principal{User: "ada", Role: authz.RoleAdministrator, Authenticated: true, Method: authz.MethodOIDC}, p, "the method survives the store")

	var stored int
	require.NoError(t, s.db().QueryRow(`SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, cookie.Value).Scan(&stored))
	assert.Zero(t, stored, "the raw token is never stored")

	require.NoError(t, m.End(ctx, httptest.NewRecorder(), request()))
	p, err = m.Principal(ctx, request())
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, p)
}

func TestDeleteUserSessionsEndsEverySessionOfThatUser(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	admin := session.NewManager(s, session.AudienceAdmin)
	listener := session.NewManager(s, session.AudienceListener)

	require.NoError(t, admin.Start(ctx, httptest.NewRecorder(), "ada", authz.RoleAdministrator, authz.MethodPassword))
	require.NoError(t, listener.Start(ctx, httptest.NewRecorder(), "ada", authz.RoleAdministrator, authz.MethodPassword))
	require.NoError(t, listener.Start(ctx, httptest.NewRecorder(), "lin", authz.RoleListener, authz.MethodPassword))

	removed, err := s.DeleteUserSessions(ctx, "ada")
	require.NoError(t, err)
	assert.Equal(t, int64(2), removed)

	var left int
	require.NoError(t, s.db().QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&left))
	assert.Equal(t, 1, left, "other users keep their sessions")
}

// A session stored before sessions recorded a method reads back with none, which the Account page
// shows as unknown and which cannot change a password.
func TestSessionStoredWithoutAMethodHasNone(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	require.NoError(t, s.CreateUser(ctx, "ada", "hash", "administrator"))
	_, err = s.db().ExecContext(ctx, `INSERT INTO sessions (token_hash, username, role, audience, created_at, last_seen_at) VALUES ('h', 'ada', 'administrator', 'admin', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`)
	require.NoError(t, err)
	record, found, err := s.Session(ctx, "h")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, authz.MethodUnknown, record.Method)

	_, err = s.db().ExecContext(ctx, `INSERT INTO sessions (token_hash, username, role, audience, method, created_at, last_seen_at) VALUES ('x', 'ada', 'administrator', 'admin', 'basic', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`)
	assert.Error(t, err, "only sessions record a method; Basic and proxy sign-in have none")
}

func TestSessionDisabledOrMissingLocalAccountIsRefused(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	m := session.NewManager(s, session.AudienceAdmin)
	start := func(username string, method authz.Method) *http.Cookie {
		rec := httptest.NewRecorder()
		require.NoError(t, m.Start(ctx, rec, username, authz.RoleAdministrator, method))
		return rec.Result().Cookies()[0]
	}
	principal := func(cookie *http.Cookie) authz.Principal {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(cookie)
		p, err := m.Principal(ctx, req)
		require.NoError(t, err)
		return p
	}

	// A disabled account's existing session row bypasses EndSessions, but validation refuses it.
	require.NoError(t, s.CreateUser(ctx, "bob", "hash", "administrator"))
	bob := start("bob", authz.MethodPassword)
	require.True(t, principal(bob).Authenticated)
	_, err = s.db().Exec(`UPDATE users SET disabled = 1 WHERE username = 'bob'`)
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, principal(bob), "a disabled account's session is refused")
	assert.Zero(t, sessionCount(t, s, "bob"), "the refused session row is removed")

	// A missing local account's password session is refused.
	require.NoError(t, s.CreateUser(ctx, "carol", "hash", "administrator"))
	carol := start("carol", authz.MethodPassword)
	require.True(t, principal(carol).Authenticated)
	_, err = s.db().Exec(`DELETE FROM users WHERE username = 'carol'`)
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, principal(carol), "a missing local account's session is refused")

	// An OIDC-only identity has no local account row and stays valid.
	sso := start("sso-user", authz.MethodOIDC)
	p := principal(sso)
	assert.True(t, p.Authenticated, "OIDC-only identities stay signed in")
	assert.Equal(t, "sso-user", p.User)

	// An OIDC session whose local account row is disabled is also refused.
	require.NoError(t, s.CreateUser(ctx, "dana", "hash", "administrator"))
	_, err = s.db().Exec(`UPDATE users SET disabled = 1 WHERE username = 'dana'`)
	require.NoError(t, err)
	dana := start("dana", authz.MethodOIDC)
	assert.Equal(t, authz.Anonymous, principal(dana), "a disabled local account rejects sessions in its name")
}
