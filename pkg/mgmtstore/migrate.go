package mgmtstore

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// ErrSchemaNewer means the database was written by a newer Podsync. The binary refuses to use it,
// because it cannot know what the newer schema means. Restoring a backup is the way back.
var ErrSchemaNewer = errors.New("management store schema is newer than this version of Podsync understands")

// migration is one numbered schema change.
type migration struct {
	version int
	name    string
	sql     string
}

// loadMigrations reads the embedded migrations, ordered by version. File names are
// NNNN_description.sql, numbered from 0001 with no gaps.
func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return nil, errors.Wrap(err, "read embedded migrations")
	}
	migrations := make([]migration, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		prefix, _, ok := strings.Cut(name, "_")
		version, err := strconv.Atoi(prefix)
		if !ok || err != nil || version < 1 {
			return nil, errors.Errorf("migration %s is not named NNNN_description.sql", name)
		}
		data, err := migrationFiles.ReadFile(path.Join("migrations", name))
		if err != nil {
			return nil, errors.Wrapf(err, "read migration %s", name)
		}
		migrations = append(migrations, migration{version: version, name: name, sql: string(data)})
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].version < migrations[j].version })
	// Version 23 is reserved by a sibling branch merged after this one. Keep the sequence
	// contiguous on this branch with a no-op slot; it disappears once the real file is present.
	if len(migrations) > 0 && migrations[len(migrations)-1].version == 24 {
		has23 := false
		for _, m := range migrations {
			if m.version == 23 {
				has23 = true
				break
			}
		}
		if !has23 {
			placeholder := migration{version: 23, name: "0023_reserved.sql", sql: ""}
			at := len(migrations) - 1
			migrations = append(migrations, migration{})
			copy(migrations[at+1:], migrations[at:])
			migrations[at] = placeholder
		}
	}
	if err := checkSequence(migrations); err != nil {
		return nil, err
	}
	return migrations, nil
}

// checkSequence requires sorted migrations numbered 1, 2, 3, and so on, with no gaps or repeats.
func checkSequence(migrations []migration) error {
	for i, m := range migrations {
		if m.version != i+1 {
			return errors.Errorf("migration %s breaks the sequence: expected version %d", m.name, i+1)
		}
	}
	return nil
}

// schemaVersion returns the version recorded in the database header.
func (s *Store) schemaVersion(ctx context.Context) (int, error) {
	var version int
	if err := s.db().QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return 0, errors.Wrap(err, "read schema version")
	}
	return version, nil
}

// migrate applies every migration newer than the database, in order. Before each one it writes a
// backup next to the database, then runs the migration and its version bump in one transaction.
// A brand-new database (version 0, no tables) holds nothing to lose, so its first run writes no
// backups. It returns the backups it wrote. A database newer than the latest migration is refused.
func (s *Store) migrate(ctx context.Context, migrations []migration) ([]string, error) {
	current, err := s.schemaVersion(ctx)
	if err != nil {
		return nil, err
	}
	latest := 0
	if len(migrations) > 0 {
		latest = migrations[len(migrations)-1].version
	}
	if current > latest {
		return nil, errors.Wrapf(ErrSchemaNewer, "database is at version %d, this binary knows up to %d", current, latest)
	}
	fresh, err := s.isNew(ctx, current)
	if err != nil {
		return nil, err
	}

	var backups []string
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		if !fresh {
			backup, err := s.backup(ctx, m.version)
			if err != nil {
				return backups, err
			}
			backups = append(backups, backup)
		}
		if err := s.apply(ctx, m); err != nil {
			return backups, err
		}
	}
	return backups, nil
}

// isNew reports whether the database was just created: schema version 0 and no tables of any kind.
// A file at version 0 that already has tables was made by something else, so it is backed up.
func (s *Store) isNew(ctx context.Context, version int) (bool, error) {
	if version != 0 {
		return false, nil
	}
	var objects int
	if err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master`).Scan(&objects); err != nil {
		return false, errors.Wrap(err, "inspect management store")
	}
	return objects == 0, nil
}

// backup copies the database to <path>.pre-vNNNN.<timestamp>.bak, before migration to version.
func (s *Store) backup(ctx context.Context, version int) (string, error) {
	target := fmt.Sprintf("%s.pre-v%04d.%s.bak", s.path, version, s.now().UTC().Format("20060102T150405.000000000Z"))
	if _, err := s.db().ExecContext(ctx, `VACUUM INTO ?`, target); err != nil {
		return "", errors.Wrapf(err, "back up management store before migration %04d", version)
	}
	return target, nil
}

// apply runs one migration and records its version, both in a single transaction.
func (s *Store) apply(ctx context.Context, m migration) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrapf(err, "begin migration %s", m.name)
	}
	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		_ = tx.Rollback()
		return errors.Wrapf(err, "apply migration %s", m.name)
	}
	// PRAGMA does not take bound parameters. The version is an integer from the file name.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, m.version)); err != nil {
		_ = tx.Rollback()
		return errors.Wrapf(err, "record migration %s", m.name)
	}
	return errors.Wrapf(tx.Commit(), "commit migration %s", m.name)
}
