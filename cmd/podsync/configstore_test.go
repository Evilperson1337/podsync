package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/services/admin"
)

const storeBaseConfig = `# Hand-written comment that the admin interface will not preserve.
[server]
port = 8080

[tokens]
youtube = "secret-key"

[feeds]
  [feeds.show]
  url = "https://rumble.com/c/show"
`

type storeFixture struct {
	store   *configEditorStore
	path    string
	updater *fakeFeedUpdater
}

func newStoreFixture(t *testing.T, content string) *storeFixture {
	t.Helper()
	t.Setenv("PODSYNC_SIGNATURES_DIR", "")
	reloader, updater, _, path := newTestReloader(t, content)
	reloader.startup = reloader.current
	composed, err := reloader.source.compose(context.Background(), []byte(content))
	require.NoError(t, err)
	reloader.appliedHash = configContentHash(composed)
	store := newConfigEditorStore(reloader.source, testSchema(), reloader, nil)
	clock := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time {
		clock = clock.Add(time.Second)
		return clock
	}
	store.environ = func() []string { return nil }
	return &storeFixture{store: store, path: path, updater: updater}
}

func (f *storeFixture) load(t *testing.T) admin.ConfigSnapshot {
	t.Helper()
	snapshot, err := f.store.Load()
	require.NoError(t, err)
	return snapshot
}

func (f *storeFixture) storedFeeds(t *testing.T) map[string]string {
	t.Helper()
	records, err := f.store.source.store.Feeds(context.Background())
	require.NoError(t, err)
	out := map[string]string{}
	for _, r := range records {
		out[r.ID] = r.Settings
	}
	return out
}

func (f *storeFixture) fileContent(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(f.path)
	require.NoError(t, err)
	return string(data)
}

func TestConfigStoreLoad(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	fx.store.environ = func() []string {
		return []string{"PODSYNC__SERVER__PORT=9000", "PODSYNC_VIMEO_API_KEY=v", "PODSYNC__NOT__REAL=1", "HOME=/root"}
	}
	snapshot := fx.load(t)

	assert.Equal(t, "toml", snapshot.Format)
	assert.NotEmpty(t, snapshot.Version)
	assert.Equal(t, int64(8080), snapshot.Document["server"].(map[string]interface{})["port"])
	assert.Equal(t, "secret-key", snapshot.Document["tokens"].(map[string]interface{})["youtube"], "the store returns raw values; the admin server masks them")
	assert.Contains(t, snapshot.Document["feeds"], "show", "feeds come from the management store")
	assert.Equal(t, []admin.EnvOverride{
		{Path: []string{"tokens", "vimeo"}, Variable: "PODSYNC_VIMEO_API_KEY"},
		{Path: []string{"server", "port"}, Variable: "PODSYNC__SERVER__PORT"},
	}, snapshot.EnvOverrides, "sorted by variable; unknown override paths are left out")
	assert.Empty(t, snapshot.PendingRestart)
	assert.Contains(t, snapshot.Tiers, admin.SettingTier{Path: []string{"feeds"}, Tier: admin.TierManagement})
	assert.Contains(t, snapshot.Tiers, admin.SettingTier{Path: []string{"server"}, Tier: admin.TierDeployment})
	assert.Contains(t, snapshot.Tiers, admin.SettingTier{Path: []string{"tokens"}, Tier: admin.TierSecret})
}

// Once imported, the editor shows the store's feeds, not the file's.
func TestConfigStoreLoadShowsTheStoresFeeds(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	require.NoError(t, os.WriteFile(fx.path, []byte(strings.Replace(storeBaseConfig, "rumble.com/c/show", "rumble.com/c/edited", 1)), 0644))
	snapshot := fx.load(t)
	show := snapshot.Document["feeds"].(map[string]interface{})["show"].(map[string]interface{})
	assert.Equal(t, "https://rumble.com/c/show", show["url"])
}

func TestConfigStoreRenderAndParse(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)

	rendered, err := fx.store.Render(snapshot.Document)
	require.NoError(t, err)
	parsed, err := fx.store.Parse(rendered)
	require.NoError(t, err)
	assert.Equal(t, int64(8080), parsed["server"].(map[string]interface{})["port"])

	_, err = fx.store.Parse([]byte("[server\nport = "))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not valid TOML")
}

// An import in the editor adds and updates feeds and keeps the rest; it cannot change deployment
// settings.
func TestConfigStoreParseImportsOnlyAddAndUpdate(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	parsed, err := fx.store.Parse([]byte(`[server]
port = 9999

[cleanup]
keep_last = 2

[feeds.other]
url = "https://rumble.com/c/other"
`))
	require.NoError(t, err)
	assert.Equal(t, int64(8080), parsed["server"].(map[string]interface{})["port"], "deployment settings keep their current values")
	assert.Equal(t, int64(2), parsed["cleanup"].(map[string]interface{})["keep_last"])
	feeds := parsed["feeds"].(map[string]interface{})
	assert.Contains(t, feeds, "other")
	assert.Contains(t, feeds, "show", "a feed missing from the imported file is kept")
	assert.Equal(t, "secret-key", parsed["tokens"].(map[string]interface{})["youtube"])
}

func TestConfigStoreValidate(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	document := fx.load(t).Document

	validation, err := fx.store.Validate(document)
	require.NoError(t, err)
	assert.True(t, validation.Valid, validation.Errors)
	assert.Contains(t, validation.Preview, "[feeds.show]")
	assert.Empty(t, validation.RestartRequired)

	document["downloader"] = map[string]interface{}{"timeout": int64(20)}
	validation, err = fx.store.Validate(document)
	require.NoError(t, err)
	assert.True(t, validation.Valid, validation.Errors)
	assert.Equal(t, []string{"downloader"}, validation.RestartRequired)
	delete(document, "downloader")

	delete(document["feeds"].(map[string]interface{})["show"].(map[string]interface{}), "url")
	document["feeds"].(map[string]interface{})["other"] = map[string]interface{}{"url": "u", "cron_schedule": "bad"}
	validation, err = fx.store.Validate(document)
	require.NoError(t, err)
	assert.False(t, validation.Valid)
	require.Len(t, validation.Errors, 2, "each problem is reported separately: %v", validation.Errors)
	paths := [][]string{validation.Errors[0].Path, validation.Errors[1].Path}
	assert.ElementsMatch(t, [][]string{{"feeds", "show", "url"}, {"feeds", "other", "cron_schedule"}}, paths, "each problem points at its option")

	document = fx.load(t).Document
	document["sever"] = map[string]interface{}{"port": int64(1)}
	validation, err = fx.store.Validate(document)
	require.NoError(t, err)
	assert.False(t, validation.Valid)
	require.Len(t, validation.Errors, 1)
	assert.Contains(t, validation.Errors[0].Message, "sever")
	assert.Equal(t, []string{"sever"}, validation.Errors[0].Path, "an unknown key is reported by the loader, not as a deployment edit")
}

func TestConfigStoreRefusesDeploymentEdits(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)
	snapshot.Document["server"].(map[string]interface{})["port"] = int64(9000)

	result, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.ErrorIs(t, err, admin.ErrInvalid)
	require.Len(t, result.Validation.Errors, 1)
	assert.Equal(t, []string{"server", "port"}, result.Validation.Errors[0].Path)
	assert.Contains(t, result.Validation.Errors[0].Message, "deployment setting")
	assert.Equal(t, storeBaseConfig, fx.fileContent(t), "nothing is written")
}

func TestConfigStoreSaveWritesFeedsToTheStore(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)
	feeds := snapshot.Document["feeds"].(map[string]interface{})
	feeds["second"] = map[string]interface{}{"url": "https://rumble.com/c/second", "page_size": int64(3)}
	snapshot.Document["cleanup"] = map[string]interface{}{"keep_last": int64(6)}

	result, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.NoError(t, err)
	assert.Equal(t, []string{"second"}, result.FeedsAdded, "the saved feed is applied immediately")
	assert.Len(t, fx.updater.feeds, 2)
	assert.Equal(t, 6, fx.updater.feeds["second"].Clean.KeepLast, "the global cleanup default is applied too")
	assert.Empty(t, result.Backup, "the file is not written")
	assert.Equal(t, storeBaseConfig, fx.fileContent(t))
	assert.Contains(t, fx.storedFeeds(t), "second")

	reloaded := fx.load(t)
	assert.Equal(t, result.Version, reloaded.Version)
	assert.Contains(t, reloaded.Document["feeds"], "second")
	assert.Equal(t, int64(6), reloaded.Document["cleanup"].(map[string]interface{})["keep_last"])

	// The editor cannot remove or rename a saved feed: permanent deletion goes through Sunset Desk.
	feeds = reloaded.Document["feeds"].(map[string]interface{})
	feeds["renamed"] = feeds["show"]
	delete(feeds, "show")
	result, err = fx.store.Save(reloaded.Document, reloaded.Version, "alice")
	require.ErrorIs(t, err, admin.ErrInvalid)
	require.Len(t, result.Validation.Errors, 1)
	assert.Equal(t, []string{"feeds", "show"}, result.Validation.Errors[0].Path)
	assert.Contains(t, result.Validation.Errors[0].Message, "Sunset Desk")
	assert.Contains(t, fx.storedFeeds(t), "show", "the feed is kept")
	assert.NotContains(t, fx.storedFeeds(t), "renamed", "nothing is written")
}

func TestConfigStoreSaveWritesSecretsToTheFile(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)
	snapshot.Document["tokens"] = map[string]interface{}{"youtube": "env:YOUTUBE_KEY"}
	t.Setenv("YOUTUBE_KEY", "from-env")

	result, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.NoError(t, err)
	written := fx.fileContent(t)
	assert.Contains(t, written, "Managed by the Podsync admin interface")
	assert.Contains(t, written, `youtube = "env:YOUTUBE_KEY"`)
	assert.Contains(t, written, "[feeds.show]", "the file keeps its own feeds")

	// The previous file, with its hand-written comment, is kept privately.
	require.NotEmpty(t, result.Backup)
	backupPath := filepath.Join(filepath.Dir(fx.path), result.Backup)
	backup, err := os.ReadFile(backupPath)
	require.NoError(t, err)
	assert.Equal(t, storeBaseConfig, string(backup))
	if runtime.GOOS != "windows" {
		info, err := os.Stat(backupPath)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}
	assert.Equal(t, "from-env", fx.updater.keys["youtube"].Get(), "the new token is applied")
}

func TestConfigStoreSaveConflict(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)
	require.NoError(t, os.WriteFile(fx.path, []byte(storeBaseConfig+"\n# hand edit\n"), 0644))

	_, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.ErrorIs(t, err, admin.ErrConflict)
	assert.Contains(t, fx.fileContent(t), "# hand edit", "the hand edit is not overwritten")
	backups, _ := fx.store.Backups()
	assert.Empty(t, backups)

	// A change in the store is a conflict too.
	snapshot = fx.load(t)
	extra, err := renderFeedDocument("extra", map[string]interface{}{"url": "https://youtube.com/channel/extra"})
	require.NoError(t, err)
	require.NoError(t, fx.store.source.store.SaveManagement(context.Background(), mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "extra", Settings: extra}}}))
	_, err = fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.ErrorIs(t, err, admin.ErrConflict)
}

func TestConfigStoreSaveInvalidWritesNothing(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)
	before := fx.storedFeeds(t)
	snapshot.Document["feeds"].(map[string]interface{})["show"].(map[string]interface{})["cron_schedule"] = "bad"

	result, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.ErrorIs(t, err, admin.ErrInvalid)
	assert.False(t, result.Validation.Valid)
	assert.NotEmpty(t, result.Validation.Errors)
	assert.Equal(t, storeBaseConfig, fx.fileContent(t))
	assert.Equal(t, before, fx.storedFeeds(t))
}

func TestConfigStoreUnchangedSaveDoesNotWrite(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)
	first, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.NoError(t, err)

	second, err := fx.store.Save(fx.load(t).Document, first.Version, "alice")
	require.NoError(t, err)
	assert.Empty(t, second.Backup, "saving identical content makes no backup")
	assert.Equal(t, first.Version, second.Version)
	assert.Equal(t, storeBaseConfig, fx.fileContent(t))
}

func TestConfigStoreBackupsArePruned(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	fx.store.maxBackups = 3
	for i := 0; i < 5; i++ {
		snapshot := fx.load(t)
		snapshot.Document["tokens"] = map[string]interface{}{"youtube": fmt.Sprintf("key-%d", i)}
		_, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
		require.NoError(t, err)
	}
	backups, err := fx.store.Backups()
	require.NoError(t, err)
	require.Len(t, backups, 3)
	assert.True(t, backups[0].CreatedAt.After(backups[2].CreatedAt), "newest first")
}

func TestConfigStoreRestoreIsRefused(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	snapshot := fx.load(t)
	snapshot.Document["tokens"] = map[string]interface{}{"youtube": "other"}
	saved, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.NoError(t, err)
	written := fx.fileContent(t)

	result, err := fx.store.Restore(saved.Backup, saved.Version, "bob")
	require.ErrorIs(t, err, admin.ErrInvalid)
	require.Len(t, result.Validation.Errors, 1)
	assert.Contains(t, result.Validation.Errors[0].Message, "copy a backup over it by hand")
	assert.Equal(t, written, fx.fileContent(t))
}

func TestConfigStoreKeepsFormat(t *testing.T) {
	t.Setenv("PODSYNC_SIGNATURES_DIR", "")
	t.Setenv("YOUTUBE_KEY", "from-env")
	path := writeConfigFile(t, "config.yaml", "server:\n  port: 8080\nfeeds:\n  show:\n    url: https://rumble.com/c/show\n")
	source := newManagedConfig(path, openTestStore(t))
	_, err := source.start(context.Background())
	require.NoError(t, err)
	store := newConfigEditorStore(source, testSchema(), nil, nil)
	store.environ = func() []string { return nil }

	snapshot, err := store.Load()
	require.NoError(t, err)
	assert.Equal(t, "yaml", snapshot.Format)
	snapshot.Document["tokens"] = map[string]interface{}{"youtube": "env:YOUTUBE_KEY"}
	snapshot.Document["feeds"].(map[string]interface{})["show"].(map[string]interface{})["page_size"] = int64(4)
	_, err = store.Save(snapshot.Document, snapshot.Version, "alice")
	require.NoError(t, err)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "youtube: env:YOUTUBE_KEY", "a YAML file stays YAML")
	assert.NotContains(t, string(data), "page_size", "the feed edit goes to the store")
	snapshot, err = store.Load()
	require.NoError(t, err)
	assert.Equal(t, int64(4), snapshot.Document["feeds"].(map[string]interface{})["show"].(map[string]interface{})["page_size"])
}

func TestWriteFileReplacingFallsBackToInPlace(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires POSIX permissions enforced for a non-root user")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0640))
	// A read-only directory prevents the temp file and rename, like a single-file bind mount.
	require.NoError(t, os.Chmod(dir, 0500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })

	require.NoError(t, writeFileReplacing(path, []byte("new content")))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new content", string(data))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0640), info.Mode().Perm(), "permissions are kept")
}

func TestReloaderSkipsUnchangedContentAndTracksRestart(t *testing.T) {
	fx := newStoreFixture(t, storeBaseConfig)
	reloader := fx.store.reloader

	changes, err := reloader.Reload("test")
	require.NoError(t, err)
	assert.True(t, changes.empty())
	assert.Zero(t, fx.updater.calls, "unchanged content is not applied again")

	require.NoError(t, os.WriteFile(fx.path, []byte(strings.Replace(storeBaseConfig, "port = 8080", "port = 9000", 1)), 0644))
	_, err = reloader.Reload("test")
	require.NoError(t, err)
	assert.Equal(t, []string{"server"}, reloader.PendingRestart())

	// Another reload does not hide the pending restart.
	require.NoError(t, os.WriteFile(fx.path, []byte(strings.Replace(storeBaseConfig, "port = 8080", "port = 9000", 1)+"\n[cleanup]\nkeep_last = 5\n"), 0644))
	_, err = reloader.Reload("test")
	require.NoError(t, err)
	assert.Equal(t, []string{"server"}, reloader.PendingRestart())
}
