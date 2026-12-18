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

// RecoveryOutcome says what EnsureRecoveryAdmin did.
type RecoveryOutcome int

const (
	// RecoveryUnchanged: the account already matched, or its password no longer comes from the
	// configuration.
	RecoveryUnchanged RecoveryOutcome = iota
	// RecoveryCreated: there was no recovery administrator, and now there is.
	RecoveryCreated
	// RecoveryPasswordUpdated: the account took the new configured hash, and its sessions ended.
	RecoveryPasswordUpdated
)

// EnsureRecoveryAdmin makes the recovery administrator match admin.password_hash, and runs on every
// start. With no recovery account it creates one. While the account's password still comes from the
// configuration, a different passwordHash replaces it and ends the account's sessions, so the old
// password stops working everywhere. After the first SetPasswordHash on the account, the
// configuration no longer changes it. It never renames the account. passwordHash must already be
// hashed; this store never sees plain passwords.
func (s *Store) EnsureRecoveryAdmin(ctx context.Context, username, passwordHash string) (RecoveryOutcome, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return RecoveryUnchanged, errors.New("the recovery administrator needs a username")
	}
	if passwordHash == "" {
		return RecoveryUnchanged, errors.New("the recovery administrator needs a password hash")
	}

	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return RecoveryUnchanged, errors.Wrap(err, "begin recovery administrator")
	}
	defer func() { _ = tx.Rollback() }()

	var (
		existing, currentHash string
		fromConfig            int
	)
	err = tx.QueryRowContext(ctx, `SELECT username, password_hash, password_from_config FROM users WHERE recovery = 1`).
		Scan(&existing, &currentHash, &fromConfig)
	now := s.timestamp()
	var outcome RecoveryOutcome
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO users (username, password_hash, role, recovery, password_from_config, created_at, updated_at) VALUES (?, ?, 'administrator', 1, 1, ?, ?)`,
			username, passwordHash, now, now); err != nil {
			return RecoveryUnchanged, errors.Wrap(err, "create the recovery administrator")
		}
		outcome = RecoveryCreated
	case err != nil:
		return RecoveryUnchanged, errors.Wrap(err, "look for a recovery administrator")
	case fromConfig == 1 && currentHash != passwordHash:
		if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE recovery = 1`, passwordHash, now); err != nil {
			return RecoveryUnchanged, errors.Wrap(err, "update the recovery administrator's password")
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE username = ?`, existing); err != nil {
			return RecoveryUnchanged, errors.Wrap(err, "end the recovery administrator's sessions")
		}
		outcome = RecoveryPasswordUpdated
	default:
		return RecoveryUnchanged, nil
	}
	if err := tx.Commit(); err != nil {
		return RecoveryUnchanged, errors.Wrap(err, "commit recovery administrator")
	}
	return outcome, nil
}

// UserByName returns the local account with that username.
func (s *Store) UserByName(ctx context.Context, username string) (User, error) {
	var (
		u                  User
		recovery, disabled int
	)
	err := s.db().QueryRowContext(ctx,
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

// ErrUserExists means a local account already has that username.
var ErrUserExists = errors.New("a user with that name already exists")

// CreateUser adds a local account. passwordHash must already be hashed. role is "administrator"
// or "listener". Recovery accounts are created only by EnsureRecoveryAdmin.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role string) error {
	username = strings.TrimSpace(username)
	if username == "" || passwordHash == "" {
		return errors.New("a user needs a username and a password hash")
	}
	if role != "administrator" && role != "listener" {
		return errors.Errorf("role %q must be administrator or listener", role)
	}
	var existing int
	if err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE username = ?`, username).Scan(&existing); err != nil {
		return errors.Wrapf(err, "look for user %s", username)
	}
	if existing > 0 {
		return ErrUserExists
	}
	now := s.timestamp()
	_, err := s.db().ExecContext(ctx,
		`INSERT INTO users (username, password_hash, role, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		username, passwordHash, role, now, now)
	return errors.Wrapf(err, "create user %s", username)
}

// SetUserDisabled disables or re-enables a local account. A disabled account cannot sign in.
func (s *Store) SetUserDisabled(ctx context.Context, username string, disabled bool) error {
	value := 0
	if disabled {
		value = 1
	}
	result, err := s.db().ExecContext(ctx, `UPDATE users SET disabled = ?, updated_at = ? WHERE username = ?`, value, s.timestamp(), username)
	if err != nil {
		return errors.Wrapf(err, "update user %s", username)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return nil
}

// SetUserDisabledAndEndSessions disables or re-enables a local account. Disabling updates the
// account and deletes every session of that user in one transaction, so a failure cannot leave a
// disabled account signed in. Re-enabling changes only the account.
func (s *Store) SetUserDisabledAndEndSessions(ctx context.Context, username string, disabled bool) error {
	value := 0
	if disabled {
		value = 1
	}
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrapf(err, "begin update user %s", username)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE users SET disabled = ?, updated_at = ? WHERE username = ?`, value, s.timestamp(), username)
	if err != nil {
		return errors.Wrapf(err, "update user %s", username)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	if disabled {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE username = ?`, username); err != nil {
			return errors.Wrapf(err, "end sessions of %s", username)
		}
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrapf(err, "update user %s", username)
	}
	return nil
}

// SetPasswordHashAndEndSessions replaces a local account's password and deletes every session of
// that user in one transaction, so a password reset cannot leave an old session usable. On the
// recovery administrator it also ends following admin.password_hash, as SetPasswordHash does.
func (s *Store) SetPasswordHashAndEndSessions(ctx context.Context, username, passwordHash string) error {
	if passwordHash == "" {
		return errors.New("a password hash is required")
	}
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrapf(err, "begin password update of %s", username)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, password_from_config = 0, updated_at = ? WHERE username = ?`, passwordHash, s.timestamp(), username)
	if err != nil {
		return errors.Wrapf(err, "update password of %s", username)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE username = ?`, username); err != nil {
		return errors.Wrapf(err, "end sessions of %s", username)
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrapf(err, "update password of %s", username)
	}
	return nil
}

// HasRecoveryAdmin reports whether a recovery administrator exists.
func (s *Store) HasRecoveryAdmin(ctx context.Context) (bool, error) {
	var count int
	if err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE recovery = 1`).Scan(&count); err != nil {
		return false, errors.Wrap(err, "look for a recovery administrator")
	}
	return count > 0, nil
}

// ListUsers returns every local account, ordered by username.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, username, password_hash, role, recovery, disabled FROM users ORDER BY username`)
	if err != nil {
		return nil, errors.Wrap(err, "list users")
	}
	defer func() { _ = rows.Close() }()
	var users []User
	for rows.Next() {
		var (
			u                  User
			recovery, disabled int
		)
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &recovery, &disabled); err != nil {
			return nil, errors.Wrap(err, "read user")
		}
		u.Recovery, u.Disabled = recovery == 1, disabled == 1
		users = append(users, u)
	}
	return users, errors.Wrap(rows.Err(), "list users")
}

// SetPasswordHash replaces a local account's password. passwordHash must already be hashed. On the
// recovery administrator it also ends following admin.password_hash, so a later start keeps it.
func (s *Store) SetPasswordHash(ctx context.Context, username, passwordHash string) error {
	if passwordHash == "" {
		return errors.New("a password hash is required")
	}
	result, err := s.db().ExecContext(ctx, `UPDATE users SET password_hash = ?, password_from_config = 0, updated_at = ? WHERE username = ?`, passwordHash, s.timestamp(), username)
	if err != nil {
		return errors.Wrapf(err, "update password of %s", username)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return nil
}
