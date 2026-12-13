package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/recovery"
)

func TestRunRecoveryBacksUpThenRehearses(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	key := filepath.Join(dir, "keys", "operator.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(key), 0o700))
	require.NoError(t, os.WriteFile(key, []byte(identity.String()+"\n"), 0o600))
	media := filepath.Join(dir, "media")
	require.NoError(t, os.MkdirAll(filepath.Join(media, "show"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(media, "show", "a.mp3"), []byte("audio"), 0o600))

	content := "[database]\ndir = \"" + filepath.ToSlash(filepath.Join(dir, "db", "badger")) + "\"\n\n" +
		"[storage]\ntype = \"local\"\n[storage.local]\ndata_dir = \"" + filepath.ToSlash(media) + "\"\n\n" +
		"[recovery]\ndirectory = \"" + filepath.ToSlash(filepath.Join(dir, "vault")) + "\"\n" +
		"recipient = \"" + identity.Recipient().String() + "\"\n" +
		"identity_file = \"" + filepath.ToSlash(key) + "\"\n\n" + settingsConfig
	path := writeConfigFile(t, "config.toml", content)

	var out bytes.Buffer
	require.Equal(t, 1, runRecovery(ctx, path, true, "", &out), "no management database exists yet")
	assert.Contains(t, out.String(), "Live data was unchanged")

	cfg, err := LoadConfig(path)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(cfg.Database.ManagementFile), 0o700))
	store, err := openManagementStore(ctx, cfg.Database.ManagementFile)
	require.NoError(t, err)
	require.NoError(t, store.Close())

	out.Reset()
	require.Equal(t, 0, runRecovery(ctx, path, true, "", &out), out.String())
	var backup recovery.Backup
	require.NoError(t, json.Unmarshal(out.Bytes(), &backup))

	out.Reset()
	require.Equal(t, 0, runRecovery(ctx, path, false, backup.ID, &out), out.String())
	lines := strings.SplitN(out.String(), "\n", 2)
	var report recovery.Rehearsal
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &report))
	assert.Equal(t, 1, report.MediaObjects)
	assert.Contains(t, lines[1], "no restore was applied")

	backupPath := filepath.Join(dir, "vault", backup.ID)
	data, err := os.ReadFile(backupPath)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(backupPath, data[:len(data)/2], 0o600))
	out.Reset()
	require.Equal(t, 1, runRecovery(ctx, path, false, backup.ID, &out))
	assert.Contains(t, out.String(), "Live data was unchanged")
}
