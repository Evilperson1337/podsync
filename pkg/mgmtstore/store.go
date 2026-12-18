// Package mgmtstore holds Podsync's management state (configuration, users, sessions, audit
// records, and operations) in SQLite, through the pure-Go modernc driver so release builds stay
// CGO-free. Episode and media data stay in Badger. See
// docs/wayfinder/tickets/0011-management-database-choice.md.
package mgmtstore

import (
	"context"
	"database/sql"
	stderrors "errors"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/errors"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// Store is an open management database.
type Store struct {
	handle atomic.Pointer[sql.DB]
	path   string
	now    func() time.Time

	// replaceMu serializes Replace; replacing is true while the database is closed for it.
	replaceMu   sync.Mutex
	replacing   atomic.Bool
	maintenance atomic.Bool
}

// ErrReplaceOutcomeUnknown means the files may have changed but the database could not reopen.
// Operators must inspect the preserved database before restarting the service.
var ErrReplaceOutcomeUnknown = stderrors.New("management database replacement outcome needs inspection")

// db is the open database. During Replace it is the closed one, so calls fail rather than reach a
// file that is being swapped.
func (s *Store) db() *sql.DB { return s.handle.Load() }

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
	tightenDatabaseFiles(path)
	return s, backups, nil
}

// privateMode is the owner-only file mode used for the management database, its SQLite sidecars,
// migration backups and restore copies.
const privateMode os.FileMode = 0600

func skipFileMode(path string) bool {
	return path == "" || path == ":memory:" || strings.HasPrefix(path, "file:")
}

// restrictFile tightens path to owner-only permissions. On Windows os.Chmod only changes the
// read-only attribute, so mode-bit errors are ignored there.
func restrictFile(path string) error {
	if skipFileMode(path) {
		return nil
	}
	if err := os.Chmod(path, privateMode); err != nil && runtime.GOOS != "windows" {
		return err
	}
	return nil
}

// prepareDatabaseFile creates the management database owner-only before SQLite opens it, and
// tightens an existing file when possible.
func prepareDatabaseFile(path string) error {
	if skipFileMode(path) {
		return nil
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, privateMode)
	if err != nil {
		return errors.Wrapf(err, "prepare management store %s", path)
	}
	if err := file.Close(); err != nil {
		return errors.Wrapf(err, "prepare management store %s", path)
	}
	_ = restrictFile(path)
	return nil
}

// tightenDatabaseFiles tightens the database and any SQLite WAL/SHM sidecars that exist. A missing
// sidecar is normal; the chmod is best effort for files SQLite creates later.
func tightenDatabaseFiles(path string) {
	if skipFileMode(path) {
		return
	}
	for _, candidate := range []string{path, path + "-wal", path + "-shm"} {
		if err := restrictFile(candidate); err != nil && !os.IsNotExist(err) {
			// Tightening an existing file is best effort; normal open errors are reported by SQLite.
			continue
		}
	}
}

// openDB opens the database without migrating it.
func openDB(path string, now func() time.Time) (*Store, error) {
	if err := prepareDatabaseFile(path); err != nil {
		return nil, err
	}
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
	tightenDatabaseFiles(path)
	s := &Store{path: path, now: now}
	s.handle.Store(db)
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db().Close()
}

// Replacing reports whether the store is closed for replacement or a failed reload requires restart.
func (s *Store) Replacing() bool { return s.replacing.Load() || s.maintenance.Load() }

// HoldMaintenance keeps the admin API unavailable across a database swap and runtime reload.
// A failed reload leaves this set until the process restarts.
func (s *Store) HoldMaintenance() { s.maintenance.Store(true) }

// ResumeService ends the restore's maintenance window after runtime settings have reloaded.
func (s *Store) ResumeService() { s.maintenance.Store(false) }

// Replace closes the database, waits until no connection is open, lets replace swap the database
// file at its path, and opens the file again, migrating it if it is older. It reopens even when
// replace fails, since replace is expected to put the old file back. While it runs, Replacing
// reports true and every other call fails with sql.ErrConnDone or "database is closed".
//
// If the database cannot be opened again, the store stays in maintenance mode until restart.
func (s *Store) Replace(ctx context.Context, replace func(path string) error) error {
	s.replaceMu.Lock()
	defer s.replaceMu.Unlock()
	s.replacing.Store(true)
	reopened := false
	defer func() {
		if reopened {
			s.replacing.Store(false)
		}
	}()

	closed := s.db()
	if err := closed.Close(); err != nil {
		// Reopening is still necessary: Close may have closed some connections.
		if reopenErr := s.reopenAfterSwap(); reopenErr == nil {
			reopened = true
		} else {
			return stderrors.Join(ErrReplaceOutcomeUnknown, err, reopenErr)
		}
		return errors.Wrap(err, "close management store for replacement")
	}
	// Close does not wait for a connection that is in use: it is closed when released. SQLite
	// removes its WAL file by name when the last connection closes, so the file is only swapped
	// once nothing holds it.
	for closed.Stats().OpenConnections > 0 {
		select {
		case <-ctx.Done():
			if reopenErr := s.reopenAfterSwap(); reopenErr != nil {
				return stderrors.Join(ErrReplaceOutcomeUnknown, ctx.Err(), reopenErr)
			}
			reopened = true
			return errors.Wrap(ctx.Err(), "wait for management store connections")
		case <-time.After(10 * time.Millisecond):
		}
	}
	replaceErr := replace(s.path)
	if err := s.reopenAfterSwap(); err != nil {
		if replaceErr != nil {
			return stderrors.Join(ErrReplaceOutcomeUnknown, replaceErr, err)
		}
		return stderrors.Join(ErrReplaceOutcomeUnknown, err)
	}
	reopened = true
	return replaceErr
}

func (s *Store) reopenAfterSwap() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.reopen(ctx)
}

func (s *Store) reopen(ctx context.Context) error {
	reopened, _, err := openWith(ctx, s.path, s.now)
	if err != nil {
		return err
	}
	s.handle.Store(reopened.db())
	return nil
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
