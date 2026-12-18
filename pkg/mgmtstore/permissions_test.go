package mgmtstore

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func assertPrivateFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err, path)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), path)
}

func TestManagementDatabaseIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix file mode bits")
	}
	path := filepath.Join(t.TempDir(), "management.db")
	// An existing looser file is tightened on open.
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	require.NoError(t, os.Chmod(path, 0o644))

	s, _, err := Open(context.Background(), path)
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	assertPrivateFile(t, path)
	require.NoError(t, s.CreateUser(context.Background(), "bob", "hash", "administrator"))
	for _, sidecar := range []string{path + "-wal", path + "-shm"} {
		if _, err := os.Stat(sidecar); err == nil {
			assertPrivateFile(t, sidecar)
		}
	}

	require.NoError(t, s.Close())
	// A fresh install also creates the database owner-only.
	fresh := filepath.Join(t.TempDir(), "fresh.db")
	freshStore, _, err := Open(context.Background(), fresh)
	require.NoError(t, err)
	defer func() { _ = freshStore.Close() }()
	assertPrivateFile(t, fresh)
}

func TestMigrationBackupsArePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix file mode bits")
	}
	migrations, err := loadMigrations()
	require.NoError(t, err)
	require.Greater(t, len(migrations), 1)
	path := filepath.Join(t.TempDir(), "management.db")
	older, err := openDB(path, fixedClock())
	require.NoError(t, err)
	_, err = older.migrate(context.Background(), migrations[:1])
	require.NoError(t, err)
	require.NoError(t, older.Close())

	s, backups, err := openWith(context.Background(), path, fixedClock())
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	require.Len(t, backups, len(migrations)-1)
	for _, backup := range backups {
		assertPrivateFile(t, backup)
	}
}

func TestSnapshotsArePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix file mode bits")
	}
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	target := filepath.Join(t.TempDir(), "snapshot.sqlite")
	require.NoError(t, s.Snapshot(context.Background(), target))
	assertPrivateFile(t, target)
}
