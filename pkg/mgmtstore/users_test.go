package mgmtstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureRecoveryAdminCreatesOnce(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	created, err := s.EnsureRecoveryAdmin(ctx, "admin", "$2a$10$hash-one")
	require.NoError(t, err)
	assert.True(t, created)

	// A second start does not replace it, even with a different name or hash.
	created, err = s.EnsureRecoveryAdmin(ctx, "other", "$2a$10$hash-two")
	require.NoError(t, err)
	assert.False(t, created)

	user, err := s.UserByName(ctx, "admin")
	require.NoError(t, err)
	assert.Equal(t, "administrator", user.Role)
	assert.True(t, user.Recovery)
	assert.False(t, user.Disabled)
	assert.Equal(t, "$2a$10$hash-one", user.PasswordHash)

	_, err = s.UserByName(ctx, "other")
	assert.True(t, errors.Is(err, ErrUserNotFound))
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

	_, err = s.db.ExecContext(ctx, `INSERT INTO users (username, password_hash, role, recovery, created_at, updated_at) VALUES ('l', 'h', 'listener', 1, 'now', 'now')`)
	assert.Error(t, err, "a recovery listener is refused")

	_, err = s.EnsureRecoveryAdmin(ctx, "admin", "h")
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO users (username, password_hash, role, recovery, created_at, updated_at) VALUES ('second', 'h', 'administrator', 1, 'now', 'now')`)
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
