package mgmtstore

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pkg/errors"
)

// ErrUserNotFound means no local account has that username.
var ErrUserNotFound = errors.New("no such user")

// User is a local account.
type User struct {
	ID           int64
	Username     string
	PasswordHash string
	Role         string // "administrator" or "listener"
	Recovery     bool
	Disabled     bool
}

// EnsureRecoveryAdmin creates the recovery administrator if there is none yet, and reports whether
// it did. It never replaces an existing recovery account, so running it on every start is safe.
// passwordHash must already be hashed; this store never sees plain passwords.
func (s *Store) EnsureRecoveryAdmin(ctx context.Context, username, passwordHash string) (bool, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return false, errors.New("the recovery administrator needs a username")
	}
	if passwordHash == "" {
		return false, errors.New("the recovery administrator needs a password hash")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, errors.Wrap(err, "begin recovery administrator")
	}
	defer func() { _ = tx.Rollback() }()

	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE recovery = 1`).Scan(&existing); err != nil {
		return false, errors.Wrap(err, "look for a recovery administrator")
	}
	if existing > 0 {
		return false, nil
	}
	now := s.timestamp()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, role, recovery, created_at, updated_at) VALUES (?, ?, 'administrator', 1, ?, ?)`,
		username, passwordHash, now, now); err != nil {
		return false, errors.Wrap(err, "create the recovery administrator")
	}
	return true, errors.Wrap(tx.Commit(), "commit recovery administrator")
}

// UserByName returns the local account with that username.
func (s *Store) UserByName(ctx context.Context, username string) (User, error) {
	var (
		u                  User
		recovery, disabled int
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, password_hash, role, recovery, disabled FROM users WHERE username = ?`, username).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &recovery, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, errors.Wrapf(err, "read user %s", username)
	}
	u.Recovery, u.Disabled = recovery == 1, disabled == 1
	return u, nil
}
