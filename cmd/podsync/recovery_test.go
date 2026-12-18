package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/recovery"
	"github.com/mxpv/podsync/pkg/signal"
)

func TestRecoveryValidationUsesEffectiveLocalMediaRoot(t *testing.T) {
	dir := t.TempDir()
	media := filepath.Join(dir, "media")
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	recipient := identity.Recipient().String()
	key := filepath.Join(dir, "keys", "identity.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(key), 0o700))
	require.NoError(t, os.WriteFile(key, []byte(identity.String()+"\n"), 0o600))
	configPath := filepath.Join(dir, "config.toml")

	legacy := func(vault, identityFile string) string {
		return fmt.Sprintf(`
[server]
data_dir = %q

[recovery]
directory = %q
recipient = %q
identity_file = %q

[feeds]
  [feeds.show]
  url = "https://example.com/show"
`, filepath.ToSlash(media), filepath.ToSlash(vault), recipient, filepath.ToSlash(identityFile))
	}

	_, err = loadConfigData(configPath, []byte(legacy(filepath.Join(media, "vault"), filepath.Join(media, "keys", "recovery.txt"))))
	require.Error(t, err, "legacy server.data_dir must be the media root for recovery checks")
	assert.Contains(t, err.Error(), "outside media storage")

	_, err = loadConfigData(configPath, []byte(legacy(filepath.Join(dir, "vault"), filepath.Join(media, "recovery.txt"))))
	require.Error(t, err, "identity inside legacy media storage must be refused")
	assert.Contains(t, err.Error(), "outside media storage")

	cfg, err := loadConfigData(configPath, []byte(legacy(filepath.Join(dir, "vault"), key)))
	require.NoError(t, err)
	assert.Equal(t, media, cfg.Storage.Local.DataDir, "the deprecated setting becomes the local media root")

	explicit := fmt.Sprintf(`
[storage]
type = "local"
[storage.local]
data_dir = %q

[recovery]
directory = %q
recipient = %q

[feeds]
  [feeds.show]
  url = "https://example.com/show"
`, filepath.ToSlash(media), filepath.ToSlash(filepath.Join(media, "vault")), recipient)
	_, err = loadConfigData(configPath, []byte(explicit))
	require.Error(t, err, "explicit local storage keeps rejecting a vault inside media")
	assert.Contains(t, err.Error(), "outside media storage")

	s3 := fmt.Sprintf(`
[server]
hostname = "https://pod.example.com"
data_dir = %q

[storage]
type = "s3"
[storage.s3]
endpoint_url = "https://s3.example.com"
region = "us-east-1"
bucket = "podsync"

[recovery]
directory = %q
recipient = %q

[feeds]
  [feeds.show]
  url = "https://example.com/show"
`, filepath.ToSlash(media), filepath.ToSlash(filepath.Join(media, "vault")), recipient)
	_, err = loadConfigData(configPath, []byte(s3))
	require.NoError(t, err, "S3 storage has no local media root to restrict")
}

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

func TestRunningVaultRestoresUnderTheOpenStoreAndReloads(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	key := filepath.Join(dir, "operator.txt")
	require.NoError(t, os.WriteFile(key, []byte(identity.String()+"\n"), 0o600))
	store, err := openManagementStore(ctx, filepath.Join(dir, "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.CreateUser(ctx, "alice", "hash", "administrator"))

	noMedia := func(context.Context, func(int, int)) ([]archive.Object, error) { return nil, nil }
	vault, err := recovery.New(recovery.Config{Directory: filepath.Join(dir, "vault"), Recipient: identity.Recipient().String(), IdentityFile: key}, store, noMedia)
	require.NoError(t, err)
	backup, err := vault.Create(ctx)
	require.NoError(t, err)
	backupData, err := os.ReadFile(filepath.Join(dir, "vault", backup.ID))
	require.NoError(t, err)
	backupSum := sha256.Sum256(backupData)
	expectedBackupSHA256 := hex.EncodeToString(backupSum[:])
	require.NoError(t, store.CreateUser(ctx, "bob", "hash", "administrator"))

	var reloads []string
	running := recoveryVaultOption(vault, store, func(reason string) (feedChanges, error) {
		assert.True(t, store.Replacing(), "requests stay in maintenance through the settings reload")
		reloads = append(reloads, reason)
		return feedChanges{}, nil
	}, func(context.Context) error { return nil }, nil, nil)
	report, err := running.Restore(ctx, backup.ID, expectedBackupSHA256)
	require.NoError(t, err)
	assert.Equal(t, backup.ID, report.BackupID)
	assert.Equal(t, []string{"restore"}, reloads, "the restored feeds and settings are loaded once")
	assert.False(t, store.Replacing(), "successful reload resumes the admin API")
	_, err = store.UserByName(ctx, "alice")
	require.NoError(t, err)
	_, err = store.UserByName(ctx, "bob")
	require.Error(t, err, "the open store reads the backup's database")

	failedReload := recoveryVaultOption(vault, store, func(string) (feedChanges, error) {
		return feedChanges{}, errors.New("settings invalid")
	}, func(context.Context) error { return nil }, nil, nil)
	_, err = failedReload.Restore(ctx, backup.ID, expectedBackupSHA256)
	require.ErrorIs(t, err, recovery.ErrAppliedReloadFailed)
	assert.True(t, store.Replacing(), "the API stays in maintenance mode until restart")
	_, err = store.UserByName(ctx, "alice")
	require.NoError(t, err, "the database was applied despite the reload failure")
}

// A restore can bring back a feed whose retired state differs from the running process, while the
// configuration it reloads is unchanged and so skipped. The scheduler gate must follow the
// restored database at once, not at the next restart (the drift P7-6 recorded).
func TestRunningVaultRestoreReconcilesTheSchedulerGate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	key := filepath.Join(dir, "operator.txt")
	require.NoError(t, os.WriteFile(key, []byte(identity.String()+"\n"), 0o600))
	cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", CronSchedule: "0 3 * * *"}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
	_, err = schedule.Apply(feedsOf(cfg))
	require.NoError(t, err)

	_, err = controller.SetFeedRetired(ctx, cfg.ID, 1, true)
	require.NoError(t, err)
	noMedia := func(context.Context, func(int, int)) ([]archive.Object, error) { return nil, nil }
	vault, err := recovery.New(recovery.Config{Directory: filepath.Join(dir, "vault"), Recipient: identity.Recipient().String(), IdentityFile: key}, store, noMedia)
	require.NoError(t, err)
	backup, err := vault.Create(ctx)
	require.NoError(t, err)
	backupData, err := os.ReadFile(filepath.Join(dir, "vault", backup.ID))
	require.NoError(t, err)
	backupSum := sha256.Sum256(backupData)

	restored, err := controller.SetFeedRetired(ctx, cfg.ID, 2, false)
	require.NoError(t, err)
	_, err = controller.ApplyFeedAction(ctx, cfg.ID, restored.Revision, mgmtstore.ActionResume)
	require.NoError(t, err)
	require.False(t, scheduler.Blocked(cfg.ID))
	_, scheduled := schedule.Lookup(cfg.ID)
	require.True(t, scheduled)

	unchanged := func(string) (feedChanges, error) { return feedChanges{}, nil }
	running := recoveryVaultOption(vault, store, unchanged, controller.Reconcile, nil, nil)
	_, err = running.Restore(ctx, backup.ID, hex.EncodeToString(backupSum[:]))
	require.NoError(t, err)

	state, err := store.FeedLifecycle(ctx, cfg.ID)
	require.NoError(t, err)
	require.True(t, state.Retired(), "the backup holds the feed retired")
	require.True(t, scheduler.Blocked(cfg.ID), "the gate closes without a restart")
	_, scheduled = schedule.Lookup(cfg.ID)
	require.False(t, scheduled, "the restored retired feed has no schedule")
	events, err := store.ListSignals(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, signal.FeedStateCorrected, events[0].Type, "the repair is recorded")
}
