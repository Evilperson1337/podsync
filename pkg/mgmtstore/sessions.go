package mgmtstore

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/session"
)

// The store implements session.Store.
var _ session.Store = (*Store)(nil)

// CreateSession stores a new session under the hash of its token.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, record session.Record) error {
	_, err := s.db().ExecContext(ctx,
		`INSERT INTO sessions (token_hash, username, role, audience, method, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tokenHash, record.User, string(record.Role), string(record.Audience), string(record.Method),
		record.CreatedAt.UTC().Format(time.RFC3339Nano), record.LastSeenAt.UTC().Format(time.RFC3339Nano))
	return errors.Wrap(err, "create session")
}

// Session returns the session stored under tokenHash, and whether there is one.
func (s *Store) Session(ctx context.Context, tokenHash string) (session.Record, bool, error) {
	var (
		record                session.Record
		role, audience, how   string
		createdAt, lastSeenAt string
	)
	err := s.db().QueryRowContext(ctx,
		`SELECT username, role, audience, method, created_at, last_seen_at FROM sessions WHERE token_hash = ?`, tokenHash).
		Scan(&record.User, &role, &audience, &how, &createdAt, &lastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return session.Record{}, false, nil
	}
	if err != nil {
		return session.Record{}, false, errors.Wrap(err, "read session")
	}
	record.Role, record.Audience, record.Method = authz.Role(role), session.Audience(audience), authz.Method(how)
	if record.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt); err != nil {
		return session.Record{}, false, errors.Wrap(err, "read session start")
	}
	if record.LastSeenAt, err = time.Parse(time.RFC3339Nano, lastSeenAt); err != nil {
		return session.Record{}, false, errors.Wrap(err, "read session last use")
	}
	return record, true, nil
}

// TouchSession records that a session was used at at.
func (s *Store) TouchSession(ctx context.Context, tokenHash string, at time.Time) error {
	_, err := s.db().ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`,
		at.UTC().Format(time.RFC3339Nano), tokenHash)
	return errors.Wrap(err, "record session use")
}

// DeleteSession removes one session.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db().ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return errors.Wrap(err, "delete session")
}

// DeleteUserSessions removes every session of username, for example when the account is disabled.
// It returns how many it removed.
func (s *Store) DeleteUserSessions(ctx context.Context, username string) (int64, error) {
	result, err := s.db().ExecContext(ctx, `DELETE FROM sessions WHERE username = ?`, username)
	if err != nil {
		return 0, errors.Wrapf(err, "delete sessions of %s", username)
	}
	return result.RowsAffected()
}
