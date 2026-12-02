// Package mgmtstore holds Podsync's management state (configuration, users, sessions, audit
// records, and operations) in SQLite, through the pure-Go modernc driver so release builds stay
// CGO-free. Episode and media data stay in Badger. See
// docs/wayfinder/tickets/0011-management-database-choice.md.
package mgmtstore

import (
	"database/sql"
	"net/url"

	"github.com/pkg/errors"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// Store is an open management database.
type Store struct {
	db   *sql.DB
	path string
}

// Open opens the database at path, creating it if needed. Every connection uses write-ahead
// logging, fully synchronous commits, foreign keys, and a busy timeout, so a commit that returns
// has reached the disk.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, errors.Wrapf(err, "open management store %s", path)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, errors.Wrapf(err, "open management store %s", path)
	}
	return &Store{db: db, path: path}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// dsn builds the driver connection string. The pragmas run on every new connection.
func dsn(path string) string {
	query := url.Values{}
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "synchronous(FULL)")
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "busy_timeout(5000)")
	return path + "?" + query.Encode()
}
