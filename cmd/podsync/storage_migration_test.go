package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func migrationConfigs(t *testing.T, extension string) (string, string) {
	t.Helper()
	root := t.TempDir()
	media := filepath.Join(root, "media")
	require.NoError(t, os.MkdirAll(media, 0755))
	source := fmt.Sprintf("[server]\nhostname='https://pods.example.test'\n[storage]\ntype='local'\n[storage.local]\ndata_dir=%q\n[database]\ndir=%q\n[tokens]\nyoutube='synthetic-token'\n", media, filepath.Join(root, "db"))
	document, err := parseConfigDocument(configFormatTOML, []byte(source))
	require.NoError(t, err)
	path := filepath.Join(root, "config"+extension)
	rendered, err := renderConfig(configFormatFor(path), document, configSchema())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, rendered, 0600))
	target := filepath.Join(root, "destination.toml")
	require.NoError(t, os.WriteFile(target, []byte("[server]\nhostname='https://pods.example.test'\n[storage]\ntype='s3'\n[storage.s3]\nbucket='migration-test'\nregion='us-east-1'\nendpoint_url='http://127.0.0.1:19000'\nserve='podsync'\n"), 0600))
	return path, target
}

func TestMigrationSwitchPreservesOtherSettingsAndSignatureRoot(t *testing.T) {
	for _, extension := range []string{".toml", ".yaml", ".json"} {
		t.Run(extension, func(t *testing.T) {
			path, target := migrationConfigs(t, extension)
			plan, err := prepareStorageMigration(path, target)
			require.NoError(t, err)
			require.NoError(t, switchMigrationConfig(plan))
			config, err := LoadConfig(path)
			require.NoError(t, err)
			assert.Equal(t, "s3", config.Storage.Type)
			assert.Equal(t, "https://pods.example.test", config.Server.Hostname)
			assert.Equal(t, plan.root, config.Signatures.RootDir)
			assert.Equal(t, StringSlice{"synthetic-token"}, config.Tokens["youtube"])
			backups, err := filepath.Glob(path + ".bak.storage-*")
			require.NoError(t, err)
			require.Len(t, backups, 1)
			backup, err := os.ReadFile(backups[0])
			require.NoError(t, err)
			assert.Equal(t, plan.before, backup)
		})
	}
}

func TestMigrationRefusesConcurrentConfigurationEdit(t *testing.T) {
	path, target := migrationConfigs(t, ".toml")
	plan, err := prepareStorageMigration(path, target)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(plan.before, []byte("\n# operator edit\n")...), 0600))
	require.ErrorContains(t, switchMigrationConfig(plan), "changed during migration")
	config, err := LoadConfig(path)
	require.NoError(t, err)
	assert.Equal(t, "local", config.Storage.Type)
}

func TestStorageMigrationRequiresOfflineDatabaseLock(t *testing.T) {
	path, target := migrationConfigs(t, ".toml")
	config, err := LoadConfig(path)
	require.NoError(t, err)
	database, err := db.NewBadger(&config.Database)
	require.NoError(t, err)
	defer database.Close()
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	var out bytes.Buffer
	assert.Equal(t, 1, runStorageMigration(t.Context(), path, target, true, &out))
	assert.Contains(t, out.String(), "stop Podsync")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestStorageMigrationRefusesEnvironmentStorageOverride(t *testing.T) {
	path, target := migrationConfigs(t, ".toml")
	t.Setenv("PODSYNC__STORAGE__TYPE", "local")
	_, err := prepareStorageMigration(path, target)
	require.Error(t, err)
}

// STORE-02: the configuration backup written by the storage switch restores the local storage
// configuration, leaving the source media in place and the public hostname unchanged.
func TestStorageMigrationRollbackRestoresLocalConfiguration(t *testing.T) {
	path, target := migrationConfigs(t, ".toml")
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	plan, err := prepareStorageMigration(path, target)
	require.NoError(t, err)
	require.NoError(t, switchMigrationConfig(plan))
	backups, err := filepath.Glob(path + ".bak.storage-*")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	backup, err := os.ReadFile(backups[0])
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, backup, 0600))

	config, err := LoadConfig(path)
	require.NoError(t, err)
	assert.Equal(t, "local", config.Storage.Type, "the backup restores local storage")
	assert.Equal(t, bytes.Clone(before), backup, "the backup is the exact prior configuration")
	assert.Equal(t, "https://pods.example.test", config.Server.Hostname, "subscriber addresses keep their host")
	assert.DirExists(t, plan.root, "the source media stays in place")
}
