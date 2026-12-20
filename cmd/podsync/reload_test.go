package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robfig/cron/v3"
	log "github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

type fakeCron struct {
	next    cron.EntryID
	entries map[cron.EntryID]string
	removed []cron.EntryID
}

func newFakeCron() *fakeCron { return &fakeCron{entries: map[cron.EntryID]string{}} }

func (f *fakeCron) AddFunc(spec string, _ func()) (cron.EntryID, error) {
	if _, err := cron.ParseStandard(spec); err != nil {
		return 0, err
	}
	f.next++
	f.entries[f.next] = spec
	return f.next, nil
}

func (f *fakeCron) Entry(id cron.EntryID) cron.Entry {
	if _, ok := f.entries[id]; !ok {
		return cron.Entry{}
	}
	return cron.Entry{ID: id, Next: time.Date(2030, 1, 1, 0, 0, 0, int(id), time.UTC)}
}

func (f *fakeCron) Remove(id cron.EntryID) {
	delete(f.entries, id)
	f.removed = append(f.removed, id)
}

type fakeQueue struct {
	enqueued []string
	watchers []update.RunWatcher
	// sequence is the lifecycle generation; a refused guarded enqueue is reported to its watcher.
	sequence uint64
}

type blockingInitialQueue struct {
	entered chan struct{}
	release chan struct{}
}

func (q *blockingInitialQueue) Enqueue(*feed.Config) bool {
	close(q.entered)
	<-q.release
	return true
}

func TestInitialEnqueueDoesNotHoldScheduleLock(t *testing.T) {
	queue := &blockingInitialQueue{entered: make(chan struct{}), release: make(chan struct{})}
	schedule := newFeedSchedule(newFakeCron(), queue, false)
	finished := make(chan error, 1)
	go func() {
		_, err := schedule.Apply(feedsOf(&feed.Config{ID: "one", UpdatePeriod: time.Hour}))
		finished <- err
	}()
	select {
	case <-queue.entered:
	case <-time.After(time.Second):
		t.Fatal("initial enqueue did not begin")
	}
	callbackDone := make(chan struct{})
	go func() {
		schedule.RemoveIfRetired("one")
		close(callbackDone)
	}()
	select {
	case <-callbackDone:
	case <-time.After(time.Second):
		t.Fatal("completion callback blocked on schedule lock during initial enqueue")
	}
	close(queue.release)
	require.NoError(t, <-finished)
}

func (q *fakeQueue) Enqueue(cfg *feed.Config) bool {
	q.enqueued = append(q.enqueued, cfg.ID)
	return true
}

func (q *fakeQueue) EnqueueWatched(cfg *feed.Config, w update.RunWatcher) bool {
	q.watchers = append(q.watchers, w)
	return q.Enqueue(cfg)
}

func (q *fakeQueue) LifecycleSequence(string) uint64 {
	return q.sequence
}

func (q *fakeQueue) EnqueueIfLifecycleSequence(cfg *feed.Config, w update.RunWatcher, sequence uint64) bool {
	if sequence != q.sequence {
		if w != nil {
			w.RunFinished(update.ErrRetired)
		}
		return false
	}
	q.watchers = append(q.watchers, w)
	return q.Enqueue(cfg)
}

type fakeFeedUpdater struct {
	mu    sync.Mutex
	feeds map[string]*feed.Config
	keys  map[model.Provider]feed.KeyProvider
	calls int

	rumbleCookiesFile string
}

func (u *fakeFeedUpdater) SetFeeds(feeds map[string]*feed.Config) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.feeds = feeds
	u.calls++
}

func (u *fakeFeedUpdater) SetKeys(keys map[model.Provider]feed.KeyProvider) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.keys = keys
}

func (u *fakeFeedUpdater) SetRumbleCookiesFile(path string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.rumbleCookiesFile = path
}

func feedsOf(configs ...*feed.Config) map[string]*feed.Config {
	feeds := map[string]*feed.Config{}
	for _, cfg := range configs {
		feeds[cfg.ID] = cfg
	}
	return feeds
}

func TestFeedScheduleApply(t *testing.T) {
	c, queue := newFakeCron(), &fakeQueue{}
	schedule := newFeedSchedule(c, queue, false)

	periodic := &feed.Config{ID: "periodic", URL: "a", UpdatePeriod: 6 * time.Hour}
	fixed := &feed.Config{ID: "fixed", URL: "b", CronSchedule: "0 3 * * *"}
	changes, err := schedule.Apply(feedsOf(periodic, fixed))
	require.NoError(t, err)
	assert.Equal(t, []string{"fixed", "periodic"}, changes.Added)
	assert.Equal(t, []string{"periodic"}, queue.enqueued, "feeds with an explicit cron_schedule wait for it")
	assert.ElementsMatch(t, []string{"@every 6h0m0s", "0 3 * * *"}, valuesOf(c.entries))
	assert.Equal(t, time.Duration(0), fixed.UpdatePeriod, "configs are not modified")
	assert.Equal(t, "", periodic.CronSchedule, "configs are not modified")

	// Equal configs loaded again (new pointers) change nothing.
	changes, err = schedule.Apply(feedsOf(
		&feed.Config{ID: "periodic", URL: "a", UpdatePeriod: 6 * time.Hour},
		&feed.Config{ID: "fixed", URL: "b", CronSchedule: "0 3 * * *"},
	))
	require.NoError(t, err)
	assert.True(t, changes.empty())
	assert.Len(t, queue.enqueued, 1)
	assert.Empty(t, c.removed)

	// Changed, removed and added feeds.
	changes, err = schedule.Apply(feedsOf(
		&feed.Config{ID: "periodic", URL: "a", UpdatePeriod: 1 * time.Hour},
		&feed.Config{ID: "added", URL: "c", UpdatePeriod: time.Hour},
	))
	require.NoError(t, err)
	assert.Equal(t, []string{"added"}, changes.Added)
	assert.Equal(t, []string{"periodic"}, changes.Updated)
	assert.Equal(t, []string{"fixed"}, changes.Removed)
	assert.Equal(t, []string{"periodic", "added"}, queue.enqueued, "only the new feed gets an initial update")
	assert.ElementsMatch(t, []string{"@every 1h0m0s", "@every 1h0m0s"}, valuesOf(c.entries))
	assert.Len(t, c.removed, 2, "the changed and the removed feed lose their old entries")
}

func TestFeedScheduleApplyNoBannerEnqueuesExplicitSchedules(t *testing.T) {
	queue := &fakeQueue{}
	schedule := newFeedSchedule(newFakeCron(), queue, true)
	_, err := schedule.Apply(feedsOf(&feed.Config{ID: "fixed", URL: "b", CronSchedule: "0 3 * * *"}))
	require.NoError(t, err)
	assert.Equal(t, []string{"fixed"}, queue.enqueued)
}

func TestFeedScheduleApplyInvalidSchedule(t *testing.T) {
	c := newFakeCron()
	schedule := newFeedSchedule(c, &fakeQueue{}, false)
	changes, err := schedule.Apply(feedsOf(
		&feed.Config{ID: "bad", URL: "a", CronSchedule: "not a schedule"},
		&feed.Config{ID: "good", URL: "b", UpdatePeriod: time.Hour},
	))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `feed "bad"`)
	assert.Equal(t, []string{"good"}, changes.Added, "other feeds are still scheduled")
	assert.Len(t, c.entries, 1)
}

func valuesOf(m map[cron.EntryID]string) []string {
	values := make([]string, 0, len(m))
	for _, v := range m {
		values = append(values, v)
	}
	return values
}

const reloadBaseConfig = `
[server]
port = 8080

[tokens]
youtube = "old-key"

[feeds]
  [feeds.show]
  url = "https://rumble.com/c/show"
`

// newTestReloader starts the way main does: the file seeds a new management store, and the running
// configuration is composed from both.
func newTestReloader(t *testing.T, content string) (*configReloader, *fakeFeedUpdater, *fakeQueue, string) {
	t.Helper()
	path := writeConfigFile(t, "config.toml", content)
	source := newManagedConfig(path, openTestStore(t))
	cfg, err := source.start(context.Background())
	require.NoError(t, err)

	queue := &fakeQueue{}
	schedule := newFeedSchedule(newFakeCron(), queue, false)
	_, err = schedule.Apply(cfg.Feeds)
	require.NoError(t, err)
	updater := &fakeFeedUpdater{}
	return &configReloader{path: path, source: source, updater: updater, schedule: schedule, current: cfg}, updater, queue, path
}

// saveFeed writes a feed to the management store, as the admin editor does.
func saveFeed(t *testing.T, reloader *configReloader, id string, table map[string]interface{}) {
	t.Helper()
	text, err := renderFeedDocument(id, table)
	require.NoError(t, err)
	require.NoError(t, reloader.source.store.SaveManagement(context.Background(), mgmtstore.ManagementChanges{
		Upsert: []mgmtstore.FeedSettings{{ID: id, Settings: text}},
	}))
}

// driftWarnings lists the warnings about file edits to management settings.
func driftWarnings(hook *test.Hook) []string {
	var messages []string
	for _, entry := range hook.AllEntries() {
		if entry.Level == log.WarnLevel && strings.Contains(entry.Message, "after it was imported") {
			messages = append(messages, entry.Message)
		}
	}
	return messages
}

// After the first start, feeds come from the store: a feed saved there is scheduled on reload, and
// a feed edited or added in the file is not, while tokens still reload from the file.
func TestConfigReloaderAppliesStoreFeedsAndFileTokens(t *testing.T) {
	reloader, updater, queue, path := newTestReloader(t, reloadBaseConfig)
	var reloaded feedChanges
	reloader.afterReload = func(changes feedChanges) { reloaded = changes }
	assert.Equal(t, 1, reloader.FeedCount())

	hook := test.NewGlobal()
	t.Cleanup(hook.Reset)
	require.NoError(t, os.WriteFile(path, []byte(`
[server]
port = 8080

[tokens]
youtube = "new-key"

[feeds]
  [feeds.show]
  url = "https://rumble.com/c/show"
  page_size = 7
  [feeds.third]
  url = "https://rumble.com/c/third"
`), 0644))
	saveFeed(t, reloader, "second", map[string]interface{}{"url": "https://rumble.com/c/second"})
	_, err := reloader.Reload("test")
	require.NoError(t, err)

	assert.Equal(t, 2, reloader.FeedCount())
	require.Len(t, updater.feeds, 2)
	assert.Contains(t, updater.feeds, "second", "a feed saved in the store is applied")
	assert.NotContains(t, updater.feeds, "third", "a feed added to the file is not")
	assert.NotEqual(t, 7, updater.feeds["show"].PageSize, "a file edit to a feed is not applied")
	require.Contains(t, updater.keys, model.ProviderYoutube)
	assert.Equal(t, "new-key", updater.keys[model.ProviderYoutube].Get(), "tokens still reload from the file")
	assert.Contains(t, updater.keys, model.ProviderRumble, "Rumble always has a key provider")
	assert.Equal(t, []string{"second"}, reloaded.Added)
	assert.Contains(t, queue.enqueued, "second", "a newly added feed gets an initial update")
	_, scheduled := reloader.schedule.Lookup("second")
	assert.True(t, scheduled, "the store's feed is scheduled without a restart")

	logged := driftWarnings(hook)
	require.Len(t, logged, 2, "one warning for each differing feed: %v", logged)
	assert.Contains(t, logged[0], "feeds.show changed in the configuration file")
	assert.Contains(t, logged[1], "feeds.third was added to the configuration file")
	for _, message := range logged {
		assert.Contains(t, message, "podsync --reimport")
		assert.NotContains(t, message, "new-key", "no token in the log")
	}

	// A later reload with the same file does not repeat the warnings.
	hook.Reset()
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(reloadBaseConfig, "old-key", "newer-key", 1)+"  page_size = 8\n"), 0644))
	_, err = reloader.Reload("test")
	require.NoError(t, err)
	assert.Empty(t, driftWarnings(hook), "each differing feed is warned about once per start")
	assert.Equal(t, "newer-key", updater.keys[model.ProviderYoutube].Get())
}

func TestReloadKeepsEditedRetiredFeedUnscheduled(t *testing.T) {
	ctx := context.Background()
	reloader, _, queue, _ := newTestReloader(t, reloadBaseConfig)
	store := reloader.source.store
	reloader.schedule.SetRetirementReader(store)
	_, err := store.SetFeedRetired(ctx, "show", 1, true)
	require.NoError(t, err)
	_, err = reloader.schedule.Apply(reloader.Current().Feeds)
	require.NoError(t, err)
	_, scheduled := reloader.schedule.Lookup("show")
	require.False(t, scheduled)
	queuedBefore := len(queue.enqueued)

	saveFeed(t, reloader, "show", map[string]interface{}{
		"url": "https://rumble.com/c/show", "cron_schedule": "0 6 * * *",
	})
	_, err = reloader.Reload("edited retired feed")
	require.NoError(t, err)
	_, scheduled = reloader.schedule.Lookup("show")
	require.False(t, scheduled)
	require.Len(t, queue.enqueued, queuedBefore, "editing a retired feed cannot queue an update")

	state, err := store.FeedLifecycle(ctx, "show")
	require.NoError(t, err)
	restored, err := store.SetFeedRetired(ctx, "show", state.Revision, false)
	require.NoError(t, err)
	_, err = store.ApplyFeedAction(ctx, "show", restored.Revision, mgmtstore.ActionResume)
	require.NoError(t, err)
	_, err = reloader.schedule.Apply(reloader.Current().Feeds)
	require.NoError(t, err)
	entry, scheduled := reloader.schedule.Lookup("show")
	require.True(t, scheduled)
	require.Equal(t, "0 6 * * *", entry.Spec)
	require.Len(t, queue.enqueued, queuedBefore, "resume does not queue a catch-up update")
}

func TestConfigReloaderKeepsRunningConfigOnError(t *testing.T) {
	reloader, updater, _, path := newTestReloader(t, reloadBaseConfig)
	before := reloader.current

	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(reloadBaseConfig, "port = 8080", "port = 8080\nprt = 3", 1)), 0644))
	_, err := reloader.Reload("test")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "prt")
	assert.Same(t, before, reloader.current)
	assert.Zero(t, updater.calls, "nothing is applied from an invalid configuration")

	reloader.validate = func(*Config) error { return assert.AnError }
	require.NoError(t, os.WriteFile(path, []byte(reloadBaseConfig), 0644))
	_, err = reloader.Reload("test")
	require.Error(t, err, "failed runtime validation also keeps the running configuration")
	assert.Zero(t, updater.calls)
}

func TestConfigReloaderDropsAllDeletedFeeds(t *testing.T) {
	reloader, updater, _, path := newTestReloader(t, reloadBaseConfig)
	ctx := context.Background()
	store := reloader.source.store
	retired, err := store.SetFeedRetired(ctx, "show", 1, true)
	require.NoError(t, err)
	_, err = store.MarkFeedDeleting(ctx, "show", retired.Revision)
	require.NoError(t, err)
	require.NoError(t, store.DeleteFeed(ctx, "show"))
	_, err = reloader.Reload("test")
	require.NoError(t, err)
	assert.Equal(t, 0, reloader.FeedCount())
	assert.Empty(t, updater.feeds)
	_, scheduled := reloader.schedule.Lookup("show")
	assert.False(t, scheduled)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "[feeds.show]", "the file is not touched")
}

// An existing installation's feeds and global settings load the same after the first start that
// moves them into the store.
func TestFirstStartKeepsAnExistingInstallationsFeeds(t *testing.T) {
	data := readFixture(t)
	path := writeConfigFile(t, "config.toml", string(data))
	before, err := loadConfigData(path, data)
	require.NoError(t, err)

	store := openTestStore(t)
	source := newManagedConfig(path, store)
	after, err := source.start(context.Background())
	require.NoError(t, err)
	imported, err := store.Imported(context.Background())
	require.NoError(t, err)
	require.True(t, imported, "the first start seeds the store")

	require.Len(t, after.Feeds, len(before.Feeds))
	for id, f := range before.Feeds {
		require.Contains(t, after.Feeds, id)
		assert.Equal(t, normalizedFeed(f), normalizedFeed(after.Feeds[id]), "feeds.%s changed", id)
	}
	assert.Equal(t, before.Cleanup, after.Cleanup)
	assert.Equal(t, before.Downloader, after.Downloader)
	assert.Equal(t, before.Tokens, after.Tokens)

	// A second start does not import again and gives the same feeds.
	again, err := newManagedConfig(path, store).start(context.Background())
	require.NoError(t, err)
	assert.Equal(t, after.Feeds, again.Feeds)
}

func TestFirstStartImportsTheGlobalManagementSettings(t *testing.T) {
	path := writeConfigFile(t, "config.toml", settingsConfig)
	store := openTestStore(t)
	cfg, err := newManagedConfig(path, store).start(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 4, cfg.Cleanup.KeepLast)
	assert.Equal(t, 15, cfg.Downloader.Timeout)

	// Later file edits to them are ignored, with one warning.
	hook := test.NewGlobal()
	t.Cleanup(hook.Reset)
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(settingsConfig, "timeout = 15", "timeout = 30", 1)), 0644))
	cfg, err = newManagedConfig(path, store).start(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 15, cfg.Downloader.Timeout)
	logged := driftWarnings(hook)
	require.Len(t, logged, 1)
	assert.Contains(t, logged[0], "downloader.timeout")
}

func TestRestartOnlyChanges(t *testing.T) {
	before := &Config{}
	after := &Config{}
	after.Server.Port = 9000
	after.Downloader.Timeout = 5
	after.Feeds = map[string]*feed.Config{"x": {}}
	assert.Equal(t, []string{"server", "downloader"}, restartOnlyChanges(before, after), "feed changes are reloadable")
	assert.Empty(t, restartOnlyChanges(before, &Config{}))
}

// The file watcher still reloads the configuration: a token edit in the file is applied, and a feed
// edit in the same file is not.
func TestWatchConfigFileReloadsDeploymentSettings(t *testing.T) {
	reloader, updater, _, path := newTestReloader(t, reloadBaseConfig)
	ctx := t.Context()
	reloaded := make(chan struct{}, 10)
	go watchConfigFile(ctx, path, 20*time.Millisecond, func() {
		_, _ = reloader.Reload("file changed")
		reloaded <- struct{}{}
	})
	time.Sleep(100 * time.Millisecond) // let the watcher record the file as it is

	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(reloadBaseConfig, "old-key", "watched-key", 1)+"  page_size = 9\n"), 0644))
	select {
	case <-reloaded:
	case <-time.After(2 * time.Second):
		t.Fatal("expected a reload")
	}
	updater.mu.Lock()
	defer updater.mu.Unlock()
	assert.Equal(t, "watched-key", updater.keys[model.ProviderYoutube].Get())
	assert.NotEqual(t, 9, updater.feeds["show"].PageSize)
}

func TestWatchConfigFileSettles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.WriteFile(path, []byte("a"), 0644))

	changed := make(chan struct{}, 10)
	ctx := t.Context()
	go watchConfigFile(ctx, path, 20*time.Millisecond, func() { changed <- struct{}{} })

	select {
	case <-changed:
		t.Fatal("no change should be reported for an unchanged file")
	case <-time.After(100 * time.Millisecond):
	}

	// Several quick writes settle into a single notification.
	for _, content := range []string{"ccc", "dddd", "eeeee"} {
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("expected a change notification")
	}
	select {
	case <-changed:
		t.Fatal("quick successive writes should produce one notification")
	case <-time.After(150 * time.Millisecond):
	}
}

// SCH-01: a feed that sets both cron_schedule and update_period runs on its cron_schedule, before
// and after a schedule change, and the change leaves one entry for the feed.
func TestCronScheduleWinsOverUpdatePeriodAcrossAChange(t *testing.T) {
	c := newFakeCron()
	schedule := newFeedSchedule(c, &fakeQueue{}, false)
	_, err := schedule.Apply(feedsOf(&feed.Config{ID: "both", URL: "a", UpdatePeriod: 2 * time.Hour, CronSchedule: "0 */3 * * *"}))
	require.NoError(t, err)
	assert.Equal(t, []string{"0 */3 * * *"}, valuesOf(c.entries))

	changes, err := schedule.Apply(feedsOf(&feed.Config{ID: "both", URL: "a", UpdatePeriod: time.Hour, CronSchedule: "30 4 * * *"}))
	require.NoError(t, err)
	assert.Equal(t, []string{"both"}, changes.Updated)
	assert.Equal(t, []string{"30 4 * * *"}, valuesOf(c.entries), "one entry, from the new cron_schedule")
	assert.Len(t, c.removed, 1, "the old entry is removed")
}
