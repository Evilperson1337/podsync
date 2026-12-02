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
	require.NoError(t, m.Start(ctx, rec, "ada", authz.RoleAdministrator))
	cookie := rec.Result().Cookies()[0]
	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.AddCookie(cookie)
		return r
	}

	p, err := m.Principal(ctx, request())
	require.NoError(t, err)
	assert.Equal(t, authz.Principal{User: "ada", Role: authz.RoleAdministrator, Authenticated: true}, p)

	var stored int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, cookie.Value).Scan(&stored))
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

	require.NoError(t, admin.Start(ctx, httptest.NewRecorder(), "ada", authz.RoleAdministrator))
	require.NoError(t, listener.Start(ctx, httptest.NewRecorder(), "ada", authz.RoleAdministrator))
	require.NoError(t, listener.Start(ctx, httptest.NewRecorder(), "lin", authz.RoleListener))

	removed, err := s.DeleteUserSessions(ctx, "ada")
	require.NoError(t, err)
	assert.Equal(t, int64(2), removed)

	var left int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&left))
	assert.Equal(t, 1, left, "other users keep their sessions")
}
