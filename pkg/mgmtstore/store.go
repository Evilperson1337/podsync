// Package mgmtstore holds Podsync's management state (configuration, users, sessions, audit
// records, and operations) in SQLite, through the pure-Go modernc driver so release builds stay
// CGO-free. Episode and media data stay in Badger. See
// docs/wayfinder/tickets/0011-management-database-choice.md.
package mgmtstore

import (
	"context"
	"database/sql"
	"net/url"
	"time"

	"github.com/pkg/errors"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// Store is an open management database.
type Store struct {
	db   *sql.DB
	path string
	now  func() time.Time
}

// Open opens the database at path, creating it if needed, and applies any pending migrations.
// A backup is written before each migration, and the backup paths are returned. A database
// written by a newer Podsync is refused with ErrSchemaNewer.
//
// Every connection uses write-ahead logging, fully synchronous commits, foreign keys, and a busy
// timeout, so a commit that returns has reached the disk.
func Open(ctx context.Context, path string) (*Store, []string, error) {
	return openWith(ctx, path, time.Now)
}

func openWith(ctx context.Context, path string, now func() time.Time) (*Store, []string, error) {
	s, err := openDB(path, now)
	if err != nil {
		return nil, nil, err
	}
	migrations, err := loadMigrations()
	if err != nil {
		_ = s.Close()
		return nil, nil, err
	}
	backups, err := s.migrate(ctx, migrations)
	if err != nil {
		_ = s.Close()
		return nil, backups, err
	}
	return s, backups, nil
}

// openDB opens the database without migrating it.
func openDB(path string, now func() time.Time) (*Store, error) {
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, errors.Wrapf(err, "open management store %s", path)
	}
	// SQLite allows one writer at a time. With several connections, concurrent writers race for
	// the file lock and can fail with SQLITE_BUSY once the busy timeout runs out, as seen on
	// Windows in CI. One connection makes them queue in the pool instead. Management traffic is
	// light, so serializing reads as well costs little.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, errors.Wrapf(err, "open management store %s", path)
	}
	return &Store{db: db, path: path, now: now}, nil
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
