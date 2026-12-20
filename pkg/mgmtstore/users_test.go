package mgmtstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/session"
)

func TestEnsureRecoveryAdminCreatesOnce(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	outcome, err := s.EnsureRecoveryAdmin(ctx, "admin", "$2a$10$hash-one")
	require.NoError(t, err)
	assert.Equal(t, RecoveryCreated, outcome)

	// A second start with the same hash changes nothing, and a different name never renames it.
	outcome, err = s.EnsureRecoveryAdmin(ctx, "other", "$2a$10$hash-one")
	require.NoError(t, err)
	assert.Equal(t, RecoveryUnchanged, outcome)

	user, err := s.UserByName(ctx, "admin")
	require.NoError(t, err)
	assert.Equal(t, "administrator", user.Role)
	assert.True(t, user.Recovery)
	assert.False(t, user.Disabled)
	assert.Equal(t, "$2a$10$hash-one", user.PasswordHash)

	_, err = s.UserByName(ctx, "other")
	assert.True(t, errors.Is(err, ErrUserNotFound))
}

func sessionCount(t *testing.T, s *Store, username string) int {
	t.Helper()
	var n int
	require.NoError(t, s.db().QueryRow(`SELECT COUNT(*) FROM sessions WHERE username = ?`, username).Scan(&n))
	return n
}

func addSession(t *testing.T, s *Store, token, username string) {
	t.Helper()
	require.NoError(t, s.CreateSession(context.Background(), token, session.Record{
		User: username, Role: authz.RoleAdministrator, Audience: session.AudienceAdmin, Method: authz.MethodPassword,
		CreatedAt: time.Now(), LastSeenAt: time.Now(),
	}))
}

// Until its password is changed in the store, the recovery administrator takes a new configured
// hash, and the change ends its sessions so the old password's sign-ins stop.
func TestEnsureRecoveryAdminFollowsTheConfiguredHash(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	_, err = s.EnsureRecoveryAdmin(ctx, "admin", "$2a$10$temporary")
	require.NoError(t, err)
	require.NoError(t, s.CreateUser(ctx, "lin", "$2a$10$lin", "administrator"))
	addSession(t, s, "t1", "admin")
	addSession(t, s, "t2", "lin")

	outcome, err := s.EnsureRecoveryAdmin(ctx, "admin", "$2a$10$from-setup")
	require.NoError(t, err)
	assert.Equal(t, RecoveryPasswordUpdated, outcome)
	user, err := s.UserByName(ctx, "admin")
	require.NoError(t, err)
	assert.Equal(t, "$2a$10$from-setup", user.PasswordHash)
	assert.Zero(t, sessionCount(t, s, "admin"), "the recovery administrator's sessions ended")
	assert.Equal(t, 1, sessionCount(t, s, "lin"), "other accounts keep theirs")

	outcome, err = s.EnsureRecoveryAdmin(ctx, "admin", "$2a$10$from-setup")
	require.NoError(t, err)
	assert.Equal(t, RecoveryUnchanged, outcome, "running again converges")
}

// A password changed in the store (the Account page, or a reset on the Users screen) is the
// account's own from then on: the configuration never replaces it again.
func TestEnsureRecoveryAdminKeepsAPasswordChangedInTheStore(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	_, err = s.EnsureRecoveryAdmin(ctx, "admin", "$2a$10$temporary")
	require.NoError(t, err)
	require.NoError(t, s.SetPasswordHash(ctx, "admin", "$2a$10$account-page"))
	addSession(t, s, "t1", "admin")

	outcome, err := s.EnsureRecoveryAdmin(ctx, "admin", "$2a$10$from-setup")
	require.NoError(t, err)
	assert.Equal(t, RecoveryUnchanged, outcome)
	user, err := s.UserByName(ctx, "admin")
	require.NoError(t, err)
	assert.Equal(t, "$2a$10$account-page", user.PasswordHash)
	assert.Equal(t, 1, sessionCount(t, s, "admin"))
}

// Migration 0006 lets an existing recovery account follow the configuration only if nobody ever
// updated it, so it cannot undo a password someone already changed.
func TestMigrationKeepsChangedRecoveryPasswords(t *testing.T) {
	ctx := context.Background()
	migrations, err := loadMigrations()
	require.NoError(t, err)
	for _, tc := range []struct {
		name    string
		updated string
		follows bool
	}{
		{name: "never updated", updated: "2026-01-01T00:00:00Z", follows: true},
		{name: "password changed", updated: "2026-02-01T00:00:00Z", follows: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "management.db")
			older, err := openDB(path, fixedClock())
			require.NoError(t, err)
			_, err = older.migrate(ctx, migrations[:5])
			require.NoError(t, err)
			_, err = older.db().Exec(`INSERT INTO users (username, password_hash, role, recovery, created_at, updated_at)
				VALUES ('admin', '$2a$10$old', 'administrator', 1, '2026-01-01T00:00:00Z', ?)`, tc.updated)
			require.NoError(t, err)
			require.NoError(t, older.Close())

			s, err := openTest(path)
			require.NoError(t, err)
			defer func() { _ = s.Close() }()
			outcome, err := s.EnsureRecoveryAdmin(ctx, "admin", "$2a$10$new")
			require.NoError(t, err)
			user, err := s.UserByName(ctx, "admin")
			require.NoError(t, err)
			if tc.follows {
				assert.Equal(t, RecoveryPasswordUpdated, outcome)
				assert.Equal(t, "$2a$10$new", user.PasswordHash)
			} else {
				assert.Equal(t, RecoveryUnchanged, outcome)
				assert.Equal(t, "$2a$10$old", user.PasswordHash)
			}
		})
	}
}

func TestEnsureRecoveryAdminNeedsNameAndHash(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	_, err = s.EnsureRecoveryAdmin(ctx, " ", "$2a$10$hash")
	assert.Error(t, err)
	_, err = s.EnsureRecoveryAdmin(ctx, "admin", "")
	assert.Error(t, err)
}

// The schema itself refuses a second recovery account and a recovery account that is not an
// administrator, so no code path can create one.
func TestUsersSchemaGuardsTheRecoveryAccount(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	_, err = s.db().ExecContext(ctx, `INSERT INTO users (username, password_hash, role, recovery, created_at, updated_at) VALUES ('l', 'h', 'listener', 1, 'now', 'now')`)
	assert.Error(t, err, "a recovery listener is refused")

	_, err = s.EnsureRecoveryAdmin(ctx, "admin", "h")
	require.NoError(t, err)
	_, err = s.db().ExecContext(ctx, `INSERT INTO users (username, password_hash, role, recovery, created_at, updated_at) VALUES ('second', 'h', 'administrator', 1, 'now', 'now')`)
	assert.Error(t, err, "a second recovery account is refused")
}

func TestCreateUserAndDisable(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	require.NoError(t, s.CreateUser(ctx, "lin", "$2a$10$hash", "listener"))
	assert.True(t, errors.Is(s.CreateUser(ctx, "lin", "$2a$10$other", "listener"), ErrUserExists))
	assert.Error(t, s.CreateUser(ctx, "bad", "$2a$10$hash", "owner"), "only the two roles exist")
	assert.Error(t, s.CreateUser(ctx, "", "$2a$10$hash", "listener"))

	user, err := s.UserByName(ctx, "lin")
	require.NoError(t, err)
	assert.Equal(t, "listener", user.Role)
	assert.False(t, user.Recovery)

	require.NoError(t, s.SetUserDisabled(ctx, "lin", true))
	user, err = s.UserByName(ctx, "lin")
	require.NoError(t, err)
	assert.True(t, user.Disabled)
	assert.True(t, errors.Is(s.SetUserDisabled(ctx, "nobody", true), ErrUserNotFound))
}

func TestListUsersAndSetPasswordHash(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	_, err = s.EnsureRecoveryAdmin(ctx, "root", "$2a$10$recovery")
	require.NoError(t, err)
	require.NoError(t, s.CreateUser(ctx, "lin", "$2a$10$lin", "listener"))
	users, err := s.ListUsers(ctx)
	require.NoError(t, err)
	require.Len(t, users, 2)
	assert.Equal(t, "lin", users[0].Username, "ordered by username")
	assert.True(t, users[1].Recovery)

	require.NoError(t, s.SetPasswordHash(ctx, "lin", "$2a$10$new"))
	lin, err := s.UserByName(ctx, "lin")
	require.NoError(t, err)
	assert.Equal(t, "$2a$10$new", lin.PasswordHash)
	assert.True(t, errors.Is(s.SetPasswordHash(ctx, "nobody", "$2a$10$x"), ErrUserNotFound))
	assert.Error(t, s.SetPasswordHash(ctx, "lin", ""))
}

func blockSessionDeletes(t *testing.T, s *Store, create bool) {
	t.Helper()
	if create {
		_, err := s.db().Exec(`CREATE TRIGGER block_sessions_delete BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'session delete blocked'); END`)
		require.NoError(t, err)
		return
	}
	_, err := s.db().Exec(`DROP TRIGGER block_sessions_delete`)
	require.NoError(t, err)
}

func TestDisableAndEndSessionsIsAtomic(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	require.NoError(t, s.CreateUser(ctx, "bob", "$2a$10$old", "administrator"))
	addSession(t, s, "t1", "bob")

	blockSessionDeletes(t, s, true)
	require.Error(t, s.SetUserDisabledAndEndSessions(ctx, "bob", true), "the session delete fails")
	user, err := s.UserByName(ctx, "bob")
	require.NoError(t, err)
	assert.False(t, user.Disabled, "the account update rolls back with the failed session delete")
	assert.Equal(t, 1, sessionCount(t, s, "bob"))
	blockSessionDeletes(t, s, false)

	require.NoError(t, s.SetUserDisabledAndEndSessions(ctx, "bob", true))
	user, err = s.UserByName(ctx, "bob")
	require.NoError(t, err)
	assert.True(t, user.Disabled)
	assert.Zero(t, sessionCount(t, s, "bob"))

	addSession(t, s, "t2", "bob")
	require.NoError(t, s.SetUserDisabledAndEndSessions(ctx, "bob", false))
	assert.Equal(t, 1, sessionCount(t, s, "bob"), "re-enabling keeps sessions")
	assert.True(t, errors.Is(s.SetUserDisabledAndEndSessions(ctx, "nobody", true), ErrUserNotFound))
}

func TestPasswordResetAndEndSessionsIsAtomic(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	require.NoError(t, s.CreateUser(ctx, "bob", "$2a$10$old", "administrator"))
	addSession(t, s, "t1", "bob")

	blockSessionDeletes(t, s, true)
	require.Error(t, s.SetPasswordHashAndEndSessions(ctx, "bob", "$2a$10$new"), "the session delete fails")
	user, err := s.UserByName(ctx, "bob")
	require.NoError(t, err)
	assert.Equal(t, "$2a$10$old", user.PasswordHash, "the password update rolls back with the failed session delete")
	assert.Equal(t, 1, sessionCount(t, s, "bob"))
	blockSessionDeletes(t, s, false)

	require.NoError(t, s.SetPasswordHashAndEndSessions(ctx, "bob", "$2a$10$new"))
	user, err = s.UserByName(ctx, "bob")
	require.NoError(t, err)
	assert.Equal(t, "$2a$10$new", user.PasswordHash)
	assert.Zero(t, sessionCount(t, s, "bob"))
	assert.True(t, errors.Is(s.SetPasswordHashAndEndSessions(ctx, "nobody", "$2a$10$x"), ErrUserNotFound))
	assert.Error(t, s.SetPasswordHashAndEndSessions(ctx, "bob", ""))
}
