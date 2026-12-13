package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewStoreRunsTheDeploymentBinaryUnpinned(t *testing.T) {
	ctx := context.Background()
	store, _, err := openWith(ctx, filepath.Join(t.TempDir(), "management.db"), fixedClock())
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	state, err := store.EngineState(ctx)
	require.NoError(t, err)
	assert.Equal(t, EngineState{Active: EngineSystem}, state)
}

// An install that predates the Engine Room gains it on upgrade, running its own binary, and its
// imported management settings are left exactly as they were: self-update is not switched on.
func TestUpgradeKeepsSettingsAndRunsTheDeploymentBinary(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "management.db")
	migrations, err := loadMigrations()
	require.NoError(t, err)
	before := 15
	require.Greater(t, len(migrations), before)

	old, err := openDB(path, fixedClock())
	require.NoError(t, err)
	_, err = old.migrate(ctx, migrations[:before])
	require.NoError(t, err)
	const imported = "[cleanup]\nkeep_last = 3\n\n[downloader]\ntimeout = 15\n"
	require.NoError(t, old.Import(ctx, "/etc/podsync/config.toml", nil, imported))
	require.NoError(t, old.Close())

	store, _, err := openWith(ctx, path, fixedClock())
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	settings, ok, err := store.Settings(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, imported, settings.Settings)
	assert.NotContains(t, settings.Settings, "self_update")
	state, err := store.EngineState(ctx)
	require.NoError(t, err)
	assert.Equal(t, EngineState{Active: EngineSystem}, state)
}

func TestEngineChangesAreRecorded(t *testing.T) {
	ctx := context.Background()
	store, _, err := openWith(ctx, filepath.Join(t.TempDir(), "management.db"), fixedClock())
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	for i, id := range []string{"2026.10.01", "2026.11.01"} {
		require.NoError(t, store.ApplyEngineChange(ctx, EngineChange{
			Install: &EngineVersion{ID: id, SHA256: "sum-" + id, InstalledAt: at.Add(time.Duration(i) * time.Hour)},
			Active:  id,
			Events:  []EngineEvent{{Action: EngineInstalled, Version: id}},
		}))
	}
	state, err := store.EngineState(ctx)
	require.NoError(t, err)
	assert.Equal(t, "2026.11.01", state.Active)
	require.Len(t, state.Versions, 2)
	assert.Equal(t, "2026.11.01", state.Versions[0].ID, "newest first")

	require.NoError(t, store.ApplyEngineChange(ctx, EngineChange{Active: "2026.10.01", Pinned: true,
		Events: []EngineEvent{{Action: EnginePinned, Version: "2026.10.01", Previous: "2026.11.01", Actor: "admin"}}}))
	assert.Error(t, store.ApplyEngineChange(ctx, EngineChange{Active: "2026.10.01", Pinned: true, Remove: []string{"2026.10.01"}}),
		"the database refuses to remove the version that runs")
	assert.Error(t, store.ApplyEngineChange(ctx, EngineChange{Active: "2020.01.01"}), "the active version must be kept")

	state, err = store.EngineState(ctx)
	require.NoError(t, err)
	assert.Equal(t, "2026.10.01", state.Active)
	assert.True(t, state.Pinned)
	assert.Len(t, state.Versions, 2, "a refused change writes nothing")

	history, err := store.EngineHistory(ctx, 10)
	require.NoError(t, err)
	require.Len(t, history, 3)
	assert.Equal(t, EngineEvent{ID: history[0].ID, Action: EnginePinned, Version: "2026.10.01", Previous: "2026.11.01", Actor: "admin", RecordedAt: history[0].RecordedAt}, history[0])
}
