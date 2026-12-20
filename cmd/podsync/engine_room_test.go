package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// A new install, from the first-run file or from the shipped example, does not self-update.
func TestSelfUpdateIsOffForANewInstall(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	settings, _, err := fx.store.source.store.Settings(context.Background())
	require.NoError(t, err)
	assert.NotContains(t, settings.Settings, "self_update")

	reloaded, _, _, _ := newTestReloader(t, storeBaseConfig)
	assert.False(t, reloaded.current.Downloader.SelfUpdate)

	example, err := os.ReadFile("../../config.toml.example")
	require.NoError(t, err)
	tree, err := toml.LoadBytes(example)
	require.NoError(t, err)
	assert.Equal(t, false, tree.Get("downloader.self_update"), "copying the example does not turn self-update on")

	path := filepath.Join(t.TempDir(), "config.toml")
	_, err = writeFirstRunConfig(path)
	require.NoError(t, err)
	firstRun, err := os.ReadFile(path)
	require.NoError(t, err)
	cfg, err := loadConfigData(path, firstRun)
	require.NoError(t, err)
	assert.False(t, cfg.Downloader.SelfUpdate)
}

// An upgraded install keeps self-update off: the store it already has gains the Engine Room with
// the deployment's binary running, and a later file edit does not turn self-update on. Only a
// management setting saved by an administrator does.
func TestSelfUpdateStaysOffAfterUpgradeUntilAnAdministratorEnablesIt(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "management.db")
	configPath := writeConfigFile(t, "config.toml", storeBaseConfig)

	start := func() (*Config, *mgmtstore.Store) {
		store, _, err := mgmtstore.Open(ctx, dbPath)
		require.NoError(t, err)
		t.Cleanup(func() { _ = store.Close() })
		cfg, err := newManagedConfig(configPath, store).start(ctx)
		require.NoError(t, err)
		return cfg, store
	}
	cfg, store := start()
	assert.False(t, cfg.Downloader.SelfUpdate)
	state, err := store.EngineState(ctx)
	require.NoError(t, err)
	assert.Equal(t, mgmtstore.EngineState{Active: mgmtstore.EngineSystem}, state)
	require.NoError(t, store.Close())

	require.NoError(t, os.WriteFile(configPath, []byte(storeBaseConfig+"\n[downloader]\nself_update = true\n"), 0o600))
	cfg, store = start()
	assert.False(t, cfg.Downloader.SelfUpdate, "the file was imported once; a later edit is ignored")
	require.NoError(t, store.Close())

	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)
	snapshot.Document["downloader"] = map[string]interface{}{"self_update": true}
	_, err = fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.NoError(t, err)
	settings, _, err := fx.store.source.store.Settings(ctx)
	require.NoError(t, err)
	assert.Contains(t, settings.Settings, "self_update = true", "an administrator turns it on in the management settings")
}
