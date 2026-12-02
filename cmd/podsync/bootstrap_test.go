package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteStarterConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	require.NoError(t, writeStarterConfig(path))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, starterConfig, data)

	err = writeStarterConfig(path)
	require.Error(t, err, "an existing file must never be overwritten")
	assert.Contains(t, err.Error(), "already exists")

	err = writeStarterConfig(filepath.Join(dir, "missing", "config.toml"))
	require.Error(t, err, "missing directories are not created")
}

func TestStarterConfigLoads(t *testing.T) {
	t.Setenv("PODSYNC_SIGNATURES_DIR", "")
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, writeStarterConfig(path))

	cfg, err := LoadConfig(path)
	require.NoError(t, err, "the starter configuration must pass strict validation")
	assert.Empty(t, cfg.Feeds)
	assert.Equal(t, "local", cfg.Storage.Type)
	assert.Equal(t, filepath.Join(dir, "data"), cfg.Storage.Local.DataDir)
	assert.Equal(t, filepath.Join(dir, "db"), cfg.Database.Dir)
	assert.Equal(t, 8080, cfg.Server.Port)
}

func TestLoadStartupConfig(t *testing.T) {
	t.Run("creates a starter config when missing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")

		cfg, password, created, err := loadStartupConfig(path)
		require.NoError(t, err)
		assert.True(t, created)
		assert.Len(t, password, 32)
		assert.Empty(t, cfg.Feeds)
		assert.True(t, cfg.Admin.Enabled)
		assert.Equal(t, "127.0.0.1", cfg.Admin.BindAddress)
		assert.Equal(t, "password", cfg.Admin.Auth)
		assert.NotEmpty(t, cfg.Admin.PasswordHash)
		_, err = os.Stat(path)
		assert.NoError(t, err)

		_, password, created, err = loadStartupConfig(path)
		require.NoError(t, err)
		assert.False(t, created, "an existing file is loaded, not recreated")
		assert.Empty(t, password, "existing configs do not expose a temporary password")
	})

	t.Run("explains how to fix a missing directory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "not-mounted", "config.toml")

		_, password, created, err := loadStartupConfig(path)
		require.Error(t, err)
		assert.False(t, created)
		assert.Empty(t, password)
		assert.Contains(t, err.Error(), "podsync --init --config")
		assert.Contains(t, err.Error(), "could not be created automatically")
	})

	t.Run("invalid config is reported, not replaced", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		require.NoError(t, os.WriteFile(path, []byte("[sever]\nport = 1\n"), 0644))

		_, password, created, err := loadStartupConfig(path)
		require.Error(t, err)
		assert.False(t, created)
		assert.Empty(t, password)
		assert.Contains(t, err.Error(), "sever")
	})
}

func TestFirstRunConfigDataLoadsInEveryFormat(t *testing.T) {
	t.Setenv("PODSYNC_SIGNATURES_DIR", "")
	for _, name := range []string{"config.toml", "config.yaml", "config.json"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			require.NoError(t, os.WriteFile(path, mustFirstRunConfigData(t, path), 0600))
			cfg, err := LoadConfig(path)
			require.NoError(t, err)
			assert.True(t, cfg.Admin.Enabled)
			assert.Equal(t, "127.0.0.1", cfg.Admin.BindAddress)
			assert.Equal(t, "password", cfg.Admin.Auth)
			assert.NotEmpty(t, cfg.Admin.PasswordHash)
			assert.Empty(t, cfg.Feeds)
			assert.Empty(t, cfg.Downloader.CustomBinary)
		})
	}
}

func mustFirstRunConfigData(t *testing.T, path string) []byte {
	t.Helper()
	data, err := firstRunConfigData(path, "$2a$10$7EqJtq98hPqEX7fNZaFWoO7eY8M5l5f8s4eXxPq9Z2kYz4j0xK2mW")
	require.NoError(t, err)
	return data
}

func TestLoadConfig_MissingFile(t *testing.T) {
	_, err := LoadConfig(filepath.Join(t.TempDir(), "config.toml"))
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrConfigNotFound))
}

func TestRunCheckConfig(t *testing.T) {
	t.Setenv("PODSYNC_SIGNATURES_DIR", "")
	dir := t.TempDir()
	valid := filepath.Join(dir, "config.toml")
	require.NoError(t, writeStarterConfig(valid))
	invalid := filepath.Join(dir, "invalid.toml")
	require.NoError(t, os.WriteFile(invalid, []byte("[feeds]\n  [feeds.a]\n  urll = \"x\"\n"), 0644))

	assert.Equal(t, 0, runCheckConfig(context.Background(), valid))
	assert.Equal(t, 1, runCheckConfig(context.Background(), invalid))
	assert.Equal(t, 1, runCheckConfig(context.Background(), filepath.Join(dir, "missing.toml")))
	_, err := os.Stat(filepath.Join(dir, "missing.toml"))
	assert.True(t, os.IsNotExist(err), "--check-config never creates files")
}

func TestLoadConfig_DataDirDefaults(t *testing.T) {
	t.Run("defaults next to the config file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.toml")
		require.NoError(t, os.WriteFile(path, []byte("[server]\nport = 8080\n"), 0644))

		cfg, err := LoadConfig(path)
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(dir, "data"), cfg.Storage.Local.DataDir)
	})

	t.Run("deprecated server.data_dir still wins", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		require.NoError(t, os.WriteFile(path, []byte("[server]\ndata_dir = \"/legacy\"\n"), 0644))

		cfg, err := LoadConfig(path)
		require.NoError(t, err)
		assert.Equal(t, "/legacy", cfg.Storage.Local.DataDir)
	})
}

func TestResolveConfigPath(t *testing.T) {
	dir := t.TempDir()
	defaultPath := filepath.Join(dir, "config.toml")
	assert.Equal(t, defaultPath, resolveConfigPath(defaultPath), "nothing exists: keep the default")

	yamlPath := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(yamlPath, []byte("{}"), 0644))
	assert.Equal(t, yamlPath, resolveConfigPath(defaultPath), "a YAML file next to a missing default is used")

	require.NoError(t, os.WriteFile(defaultPath, []byte(""), 0644))
	assert.Equal(t, defaultPath, resolveConfigPath(defaultPath), "an existing config.toml always wins")

	custom := filepath.Join(dir, "podsync.toml")
	assert.Equal(t, custom, resolveConfigPath(custom), "explicit non-default paths are never changed")
}
