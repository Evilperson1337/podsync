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
	_, err = s.db().ExecContext(ctx, `INSERT INTO sessions (token_hash, username, role, audience, created_at, last_seen_at) VALUES ('h', 'ada', 'administrator', 'admin', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`)
	require.NoError(t, err)
	record, found, err := s.Session(ctx, "h")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, authz.MethodUnknown, record.Method)

	_, err = s.db().ExecContext(ctx, `INSERT INTO sessions (token_hash, username, role, audience, method, created_at, last_seen_at) VALUES ('x', 'ada', 'administrator', 'admin', 'basic', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`)
	assert.Error(t, err, "only sessions record a method; Basic and proxy sign-in have none")
}
