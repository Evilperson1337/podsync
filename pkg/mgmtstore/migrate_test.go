package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixedClock() func() time.Time {
	tick := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	return func() time.Time {
		tick = tick.Add(time.Second)
		return tick
	}
}

func tableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&count))
	return count == 1
}

func TestLoadMigrationsIsANumberedSequence(t *testing.T) {
	migrations, err := loadMigrations()
	require.NoError(t, err)
	require.NotEmpty(t, migrations)
	for i, m := range migrations {
		assert.Equal(t, i+1, m.version, m.name)
	}
}

func TestOpenMigratesEmptyStoreToLatest(t *testing.T) {
	migrations, err := loadMigrations()
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "management.db")

	s, backups, err := openWith(context.Background(), path, fixedClock())
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	version, err := s.schemaVersion(context.Background())
	require.NoError(t, err)
	assert.Equal(t, len(migrations), version)
	assert.True(t, tableExists(t, s.db, "outbox"))

	require.Len(t, backups, len(migrations), "one backup before each migration")
	for _, backup := range backups {
		_, err := os.Stat(backup)
		assert.NoError(t, err, "backup %s exists", backup)
	}
}

func TestOpenTwiceWritesNoNewBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "management.db")
	s, _, err := Open(context.Background(), path)
	require.NoError(t, err)
	require.NoError(t, s.Close())

	s, backups, err := Open(context.Background(), path)
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	assert.Empty(t, backups, "an up-to-date store needs no migration and no backup")
}

func TestOpenRefusesNewerSchema(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "management.db")
	s, err := openDB(path, time.Now)
	require.NoError(t, err)
	_, err = s.db.Exec(`PRAGMA user_version = 999`)
	require.NoError(t, err)
	require.NoError(t, s.Close())

	_, backups, err := Open(context.Background(), path)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrSchemaNewer), "error is %v", err)
	assert.Empty(t, backups)

	matches, err := filepath.Glob(filepath.Join(dir, "*.bak"))
	require.NoError(t, err)
	assert.Empty(t, matches, "a refused store is not touched")
}

func TestMigrateBacksUpBeforeEachMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "management.db")
	s, err := openDB(path, fixedClock())
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	migrations := []migration{
		{version: 1, name: "0001_first.sql", sql: `CREATE TABLE first (x INTEGER)`},
		{version: 2, name: "0002_second.sql", sql: `CREATE TABLE second (x INTEGER)`},
	}
	backups, err := s.migrate(context.Background(), migrations)
	require.NoError(t, err)
	require.Len(t, backups, 2)
	assert.Contains(t, backups[0], ".pre-v0001.")
	assert.Contains(t, backups[1], ".pre-v0002.")

	// The backup taken before migration 2 holds migration 1's table and not migration 2's.
	before2, err := sql.Open("sqlite", backups[1])
	require.NoError(t, err)
	defer func() { _ = before2.Close() }()
	assert.True(t, tableExists(t, before2, "first"))
	assert.False(t, tableExists(t, before2, "second"))
	var version int
	require.NoError(t, before2.QueryRow(`PRAGMA user_version`).Scan(&version))
	assert.Equal(t, 1, version)
}

func TestMigrateFailureRollsBackThatMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "management.db")
	s, err := openDB(path, fixedClock())
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	migrations := []migration{
		{version: 1, name: "0001_first.sql", sql: `CREATE TABLE first (x INTEGER)`},
		{version: 2, name: "0002_broken.sql", sql: `CREATE TABLE half (x INTEGER); CREATE TABLE broken (`},
	}
	backups, err := s.migrate(context.Background(), migrations)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "0002_broken.sql")
	require.Len(t, backups, 2, "the backup is written before the failing migration runs")

	version, err := s.schemaVersion(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, version, "the failed migration does not bump the version")
	assert.True(t, tableExists(t, s.db, "first"))
	assert.False(t, tableExists(t, s.db, "half"), "a failed migration leaves nothing behind")
}

func TestCheckSequenceRejectsGapsAndRepeats(t *testing.T) {
	assert.NoError(t, checkSequence([]migration{{version: 1, name: "0001_a.sql"}, {version: 2, name: "0002_b.sql"}}))

	err := checkSequence([]migration{{version: 1, name: "0001_a.sql"}, {version: 3, name: "0003_c.sql"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "0003_c.sql")

	err = checkSequence([]migration{{version: 1, name: "0001_a.sql"}, {version: 1, name: "0001_again.sql"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "0001_again.sql")

	assert.Error(t, checkSequence([]migration{{version: 2, name: "0002_first.sql"}}), "numbering starts at 1")
}
