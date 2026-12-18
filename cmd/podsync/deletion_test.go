package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/recovery"
	"github.com/mxpv/podsync/pkg/safeguard"
	"github.com/mxpv/podsync/pkg/signal"
	"github.com/mxpv/podsync/services/admin"
	"github.com/mxpv/podsync/services/update"
)

// deletionFixture is a running Podsync in miniature: feed "show" and its neighbour "showcase",
// whose ID starts with "show", each with RSS, media and an episode record; the management store;
// a Recovery Vault; and the runtime (gate, schedule, configuration) built from the store.
type deletionFixture struct {
	store      *mgmtstore.Store
	dataDir    string
	database   *db.Badger
	manager    *update.Manager
	vault      *recovery.Vault
	scheduler  *update.Scheduler
	schedule   *feedSchedule
	controller *retirementController
	deletion   *feedDeletion
	ops        *operation.Registry
	updates    *heldRetirementUpdate
	reloads    int
}

var deletionFeeds = []*feed.Config{
	{ID: "show", URL: "https://example.com/show", CronSchedule: "0 3 * * *", Format: model.FormatAudio},
	{ID: "showcase", URL: "https://example.com/showcase", CronSchedule: "0 4 * * *", Format: model.FormatAudio},
}

func newDeletionFixture(t *testing.T) *deletionFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	f := &deletionFixture{dataDir: filepath.Join(dir, "data")}
	var err error
	f.store, err = openManagementStore(ctx, filepath.Join(dir, "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.store.Close() })
	imported := make([]mgmtstore.ImportedFeed, 0, len(deletionFeeds))
	for _, cfg := range deletionFeeds {
		imported = append(imported, mgmtstore.ImportedFeed{ID: cfg.ID, Settings: `url = "` + cfg.URL + `"`})
	}
	require.NoError(t, f.store.Import(ctx, "config.toml", imported, ""))

	f.database, err = db.NewBadger(&db.Config{Dir: filepath.Join(dir, "db")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.database.Close() })
	for _, cfg := range deletionFeeds {
		require.NoError(t, f.database.AddFeed(ctx, cfg.ID, &model.Feed{ID: cfg.ID, Title: cfg.ID, Format: model.FormatAudio, Episodes: []*model.Episode{
			{ID: "e1", Title: "Episode", VideoURL: "https://example.com/e1", PubDate: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Status: model.EpisodePublished, Size: 5},
		}}))
		require.NoError(t, os.MkdirAll(filepath.Join(f.dataDir, cfg.ID), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(f.dataDir, cfg.ID+".xml"), []byte("<rss>"+cfg.ID+"</rss>"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(f.dataDir, cfg.ID, "e1.mp3"), []byte("media of "+cfg.ID), 0o644))
	}
	storage, err := fs.NewLocal(f.dataDir, false)
	require.NoError(t, err)
	f.manager, err = update.NewUpdater(feedsOf(deletionFeeds...), nil, "https://podsync.test", "", nil, f.database, storage)
	require.NoError(t, err)
	f.manager.SetEpisodePolicies(f.store)
	f.ops = operation.NewRegistry(nil)

	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	inventory := func(ctx context.Context, progress func(int, int)) ([]archive.Object, error) {
		return f.manager.ArchiveInventory(ctx, progress)
	}
	f.vault, err = recovery.New(recovery.Config{Directory: filepath.Join(dir, "vault"), Recipient: identity.Recipient().String()}, f.store, inventory)
	require.NoError(t, err)
	f.start(t)
	return f
}

// start builds the runtime from the store as main does at startup: the gate of each retired feed
// closed, then Reconcile schedules the rest. Calling it again stands for a restart.
func (f *deletionFixture) start(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	f.updates = &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	f.scheduler = update.NewScheduler(f.updates, 1, 2)
	retired, err := f.store.StoppedFeedIDs(ctx)
	require.NoError(t, err)
	for id := range retired {
		f.scheduler.Retire(id, nil)
	}
	runCtx, cancel := context.WithCancel(ctx)
	f.scheduler.Start(runCtx)
	t.Cleanup(func() { cancel(); f.scheduler.Stop() })
	f.schedule = newFeedSchedule(newFakeCron(), f.scheduler, false)
	f.schedule.SetRetirementReader(f.store)
	reloader := &configReloader{current: &Config{Feeds: f.storedFeeds(t)}}
	f.controller = &retirementController{store: f.store, scheduler: f.scheduler, schedule: f.schedule, reloader: reloader}
	f.deletion = &feedDeletion{lifecycle: f.controller, vault: f.vault, data: f.manager, ops: f.ops, reload: func(string) (feedChanges, error) {
		f.reloads++
		feeds := f.storedFeeds(t)
		reloader.mu.Lock()
		reloader.current = &Config{Feeds: feeds}
		reloader.mu.Unlock()
		f.manager.SetFeeds(feeds)
		return f.schedule.Apply(feeds)
	}}
	require.NoError(t, f.controller.Reconcile(ctx))
}

// storedFeeds is the configuration a reload composes: the feeds the store still has.
func (f *deletionFixture) storedFeeds(t *testing.T) map[string]*feed.Config {
	t.Helper()
	states, err := f.store.FeedLifecycles(context.Background())
	require.NoError(t, err)
	feeds := map[string]*feed.Config{}
	for _, state := range states {
		for _, cfg := range deletionFeeds {
			if cfg.ID == state.ID {
				feeds[cfg.ID] = cfg
			}
		}
	}
	return feeds
}

func (f *deletionFixture) retire(t *testing.T, id string) {
	t.Helper()
	state, err := f.store.FeedLifecycle(context.Background(), id)
	require.NoError(t, err)
	_, err = f.controller.SetFeedRetired(context.Background(), id, state.Revision, true)
	require.NoError(t, err)
}

// files returns every file in storage with its bytes.
func (f *deletionFixture) files(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, filepath.WalkDir(f.dataDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		rel, _ := filepath.Rel(f.dataDir, path)
		files[filepath.ToSlash(rel)] = string(data)
		return err
	}))
	return files
}

func (f *deletionFixture) neighbourFiles(t *testing.T) map[string]string {
	t.Helper()
	files := f.files(t)
	for name := range files {
		if name != "showcase.xml" && !strings.HasPrefix(name, "showcase/") {
			delete(files, name)
		}
	}
	require.Len(t, files, 2)
	return files
}

func (f *deletionFixture) deletedEvents(t *testing.T) int {
	t.Helper()
	events, err := f.store.ListSignals(context.Background(), 100)
	require.NoError(t, err)
	count := 0
	for _, event := range events {
		if event.Type == signal.FeedDeleted {
			count++
		}
	}
	return count
}

func acceptAll(admin.FeedDeletionPlan) error { return nil }

// assertDeleted checks that "show" is gone everywhere and "showcase" is exactly as before.
func (f *deletionFixture) assertDeleted(t *testing.T, neighbour map[string]string) {
	t.Helper()
	ctx := context.Background()
	_, err := f.store.FeedLifecycle(ctx, "show")
	require.ErrorIs(t, err, sql.ErrNoRows, "the feed record is gone")
	assert.Equal(t, neighbour, f.files(t), "only the neighbour's files are left, byte for byte")
	data, err := f.manager.FeedData(ctx, "show")
	require.NoError(t, err)
	assert.Zero(t, data.Episodes, "the episode records are gone")
	data, err = f.manager.FeedData(ctx, "showcase")
	require.NoError(t, err)
	assert.Equal(t, 1, data.Episodes, "the neighbour's episode record stays")
	assert.Equal(t, 1, f.deletedEvents(t), "the deletion is recorded once")
	assert.False(t, f.scheduler.Blocked("show"), "the gate of the deleted ID is gone")
	_, configured := f.controller.reloader.Current().Feeds["show"]
	assert.False(t, configured, "the feed left the running configuration")
	_, scheduled := f.schedule.Lookup("showcase")
	assert.True(t, scheduled, "the neighbour keeps its schedule")
}

func TestFeedDeletionNeedsRetirementAndABackupMadeAfterIt(t *testing.T) {
	ctx := context.Background()
	f := newDeletionFixture(t)
	neighbour := f.neighbourFiles(t)

	_, err := f.deletion.DeletionPlan(ctx, "show")
	require.ErrorIs(t, err, mgmtstore.ErrFeedNotRetired, "an active feed has no deletion plan")
	_, err = f.deletion.DeleteFeed(ctx, "show", acceptAll)
	require.ErrorIs(t, err, mgmtstore.ErrFeedNotRetired)
	_, err = f.deletion.DeletionPlan(ctx, "missing")
	require.ErrorIs(t, err, sql.ErrNoRows)

	before, err := f.vault.Create(ctx)
	require.NoError(t, err)
	time.Sleep(10 * time.Millisecond)
	f.retire(t, "show")

	withoutVault := *f.deletion
	withoutVault.vault = nil
	_, err = withoutVault.DeletionPlan(ctx, "show")
	require.ErrorIs(t, err, admin.ErrDeletionNeedsVault)

	plan, err := f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err)
	assert.Nil(t, plan.Backup, "a backup made before the retirement does not count")
	names := make([]string, 0, len(plan.Files))
	for _, file := range plan.Files {
		names = append(names, file.Name)
	}
	assert.Equal(t, []string{"show.xml", "show/e1.mp3"}, names, "the plan lists exactly the feed's files")
	assert.Equal(t, 1, plan.Episodes)

	failing := *f.deletion
	failing.vault = failingVault{f.vault}
	_, err = failing.DeleteFeed(ctx, "show", acceptAll)
	require.ErrorIs(t, err, admin.ErrDeletionBackup)
	state, err := f.store.FeedLifecycle(ctx, "show")
	require.NoError(t, err)
	assert.False(t, state.Deleting(), "a failed backup deletes nothing")
	assert.Len(t, f.files(t), 4)

	refused := errors.New("refused")
	_, err = f.deletion.DeleteFeed(ctx, "show", func(admin.FeedDeletionPlan) error { return refused })
	require.ErrorIs(t, err, refused)
	assert.Len(t, f.files(t), 4, "a plan that is not accepted deletes nothing")

	result, err := f.deletion.DeleteFeed(ctx, "show", func(seen admin.FeedDeletionPlan) error {
		assert.Equal(t, plan, seen, "the plan carried out is the one shown")
		return nil
	})
	require.NoError(t, err)
	assert.NotEqual(t, before.ID, result.BackupID, "a backup is created first")
	assert.Equal(t, admin.FeedDeletionResult{FeedID: "show", BackupID: result.BackupID, Files: 2, Bytes: plan.Bytes, Episodes: 1}, result)
	backups, err := f.vault.List(ctx)
	require.NoError(t, err)
	assert.Len(t, backups, 2)
	assert.Equal(t, 1, f.reloads)
	f.assertDeleted(t, neighbour)
}

type failingVault struct{ deletionVault }

func (failingVault) Create(context.Context) (recovery.Backup, error) {
	return recovery.Backup{}, errors.New("disk full")
}

// stoppingData stops (fails) after deleting the files and episode records, before the store
// removes the feed's management records.
type stoppingData struct{ feedData }

func (d stoppingData) DeleteFeedData(ctx context.Context, id string) error {
	if err := d.feedData.DeleteFeedData(ctx, id); err != nil {
		return err
	}
	return errors.New("stopped")
}

// The crash point: Podsync stops after the store commit that starts the deletion and before the
// media removal. The feed stays retired and blocked through the restart, cannot be restored,
// and confirming its plan again finishes the deletion.
func TestFeedDeletionFinishesAfterAStopBetweenTheCommitAndTheMediaRemoval(t *testing.T) {
	ctx := context.Background()
	f := newDeletionFixture(t)
	neighbour := f.neighbourFiles(t)
	f.retire(t, "show")
	_, err := f.vault.Create(ctx)
	require.NoError(t, err)
	plan, err := f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err)
	require.NotNil(t, plan.Backup, "the backup made after retirement is used")

	// What step 3 commits, and nothing after it: the process stops here.
	_, err = f.store.MarkFeedDeleting(ctx, "show", plan.Feed.Revision)
	require.NoError(t, err)
	f.start(t)

	assert.True(t, f.scheduler.Blocked("show"), "after the restart the feed is still blocked")
	_, scheduled := f.schedule.Lookup("show")
	assert.False(t, scheduled, "and still has no schedule")
	assert.Zero(t, f.deletedEvents(t))
	state, err := f.store.FeedLifecycle(ctx, "show")
	require.NoError(t, err)
	assert.True(t, state.Retired())
	_, err = f.controller.SetFeedRetired(ctx, "show", state.Revision, false)
	require.ErrorIs(t, err, mgmtstore.ErrFeedDeleting, "a half-deleted feed cannot be restored")

	retry, err := f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err, "the retry is not refused for a missing record")
	assert.True(t, retry.Feed.Deleting(), "the plan says the deletion stopped partway")
	assert.Len(t, retry.Files, 2, "and lists what is left")
	_, err = f.deletion.DeleteFeed(ctx, "show", acceptAll)
	require.NoError(t, err)
	f.assertDeleted(t, neighbour)

	_, err = f.deletion.DeletionPlan(ctx, "show")
	require.ErrorIs(t, err, sql.ErrNoRows, "a finished deletion leaves nothing to plan")
}

// A stop after the media removal and before the final commit is finished the same way.
func TestFeedDeletionFinishesAfterAStopBeforeTheFinalCommit(t *testing.T) {
	ctx := context.Background()
	f := newDeletionFixture(t)
	neighbour := f.neighbourFiles(t)
	f.retire(t, "show")
	stopping := *f.deletion
	stopping.data = stoppingData{f.manager}
	_, err := stopping.DeleteFeed(ctx, "show", acceptAll)
	require.ErrorIs(t, err, admin.ErrDeletionIncomplete)
	state, err := f.store.FeedLifecycle(ctx, "show")
	require.NoError(t, err)
	assert.True(t, state.Deleting())
	assert.True(t, f.scheduler.Blocked("show"))

	retry, err := f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, retry.Files)
	assert.Zero(t, retry.Episodes)
	_, err = f.deletion.DeleteFeed(ctx, "show", acceptAll)
	require.NoError(t, err)
	f.assertDeleted(t, neighbour)
}

func TestFeedDeletionStillWorksOnRetiredPausedAndUnpublishedFeed(t *testing.T) {
	ctx := context.Background()
	f := newDeletionFixture(t)
	neighbour := f.neighbourFiles(t)
	state, err := f.controller.ApplyFeedAction(ctx, "show", 1, mgmtstore.ActionPause)
	require.NoError(t, err)
	state, err = f.controller.ApplyFeedAction(ctx, "show", state.Revision, mgmtstore.ActionRetire)
	require.NoError(t, err)
	state, err = f.controller.ApplyFeedAction(ctx, "show", state.Revision, mgmtstore.ActionUnpublish)
	require.NoError(t, err)
	assert.True(t, state.Retired())
	assert.True(t, state.Paused())
	assert.True(t, state.Unpublished())
	_, err = f.vault.Create(ctx)
	require.NoError(t, err)
	plan, err := f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, plan.Blockers)
	_, err = f.deletion.DeleteFeed(ctx, "show", acceptAll)
	require.NoError(t, err)
	f.assertDeleted(t, neighbour)
}

func TestFeedDeletionWaitsForAnActiveUpdate(t *testing.T) {
	ctx := context.Background()
	f := newDeletionFixture(t)
	require.True(t, f.scheduler.Enqueue(deletionFeeds[0]))
	select {
	case <-f.updates.started:
	case <-time.After(5 * time.Second):
		t.Fatal("update did not start")
	}
	f.retire(t, "show")
	before := f.files(t)
	plan, err := f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err)
	require.Len(t, plan.Blockers, 1)
	assert.Equal(t, "active_update", plan.Blockers[0].Kind)
	_, err = f.deletion.DeleteFeed(ctx, "show", acceptAll)
	var blocked *admin.DeletionBlockedError
	require.ErrorAs(t, err, &blocked)
	assert.Equal(t, before, f.files(t), "a blocked deletion changes no files")
	assert.Zero(t, f.deletedEvents(t), "a blocked deletion records no feed_deleted event")
	close(f.updates.release)
	require.Eventually(t, func() bool { return !f.scheduler.InFlightFeed("show") }, time.Second, time.Millisecond)
	plan, err = f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, plan.Blockers)
}

func assertDeletionBlocked(t *testing.T, f *deletionFixture, id, kind, name string) {
	t.Helper()
	ctx := context.Background()
	before := f.files(t)
	plan, err := f.deletion.DeletionPlan(ctx, id)
	require.NoError(t, err)
	found := false
	for _, blocker := range plan.Blockers {
		if blocker.Kind == kind && (name == "" || blocker.Name == name) {
			found = true
			assert.Contains(t, blocker.Message, name)
		}
	}
	assert.True(t, found, "expected blocker %s for %s, got %+v", kind, name, plan.Blockers)
	if kind != "active_operation" && kind != "recovery_operation" && kind != "active_update" {
		assert.NotEmpty(t, plan.Findings, "object blockers come from the shared findings model")
	}
	_, err = f.deletion.DeleteFeed(ctx, id, acceptAll)
	var blocked *admin.DeletionBlockedError
	require.ErrorAs(t, err, &blocked)
	assert.Equal(t, before, f.files(t), "blocked deletion changes no files")
	state, err := f.store.FeedLifecycle(ctx, id)
	require.NoError(t, err)
	assert.False(t, state.Deleting(), "blocked deletion does not mark the feed deleting")
	assert.Zero(t, f.deletedEvents(t), "blocked deletion records no feed_deleted event")
	backups, err := f.vault.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, backups, "blocked deletion creates no backup")
}

func TestFeedDeletionBlocksOnActiveOperations(t *testing.T) {
	ctx := context.Background()
	f := newDeletionFixture(t)
	f.retire(t, "show")
	queued := f.ops.Start(operation.Spec{Kind: "signature-job", Label: "Check: show", FeedID: "show", Owner: "admin"})
	assertDeletionBlocked(t, f, "show", "active_operation", "")
	require.NoError(t, f.ops.Running(queued.ID))
	assertDeletionBlocked(t, f, "show", "active_operation", "")
	require.NoError(t, f.ops.Cancel(queued.ID))

	recovery := f.ops.Start(operation.Spec{Kind: operation.Kind("recovery-backup"), Label: "Create encrypted backup", Owner: "admin"})
	assertDeletionBlocked(t, f, "show", "recovery_operation", "")
	require.NoError(t, f.ops.Cancel(recovery.ID))

	plan, err := f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, plan.Blockers)
}

func TestFeedDeletionBlocksOnStorageFindings(t *testing.T) {
	ctx := context.Background()
	f := newDeletionFixture(t)
	f.retire(t, "show")
	neighbour := f.neighbourFiles(t)

	policy, err := f.store.ChangeEpisodePolicy(ctx, "show", "e1", "protect", "admin", 0)
	require.NoError(t, err)
	assertDeletionBlocked(t, f, "show", "protected", "show/e1.mp3")
	_, err = f.store.ChangeEpisodePolicy(ctx, "show", "e1", "unprotect", "admin", policy.Revision)
	require.NoError(t, err)

	staged := filepath.Join(f.dataDir, "show", "e1.mp3.tmp-123456")
	require.NoError(t, os.WriteFile(staged, []byte("partial"), 0o644))
	assertDeletionBlocked(t, f, "show", "staged", "show/e1.mp3.tmp-123456")
	require.NoError(t, os.Remove(staged))

	unknown := filepath.Join(f.dataDir, "show", "unclassified.bin")
	require.NoError(t, os.WriteFile(unknown, []byte("unclassified"), 0o644))
	assertDeletionBlocked(t, f, "show", "unknown", "show/unclassified.bin")
	require.NoError(t, os.Remove(unknown))

	nested := &feed.Config{ID: "show/inner", URL: "https://example.com/inner", Format: model.FormatAudio}
	feeds := feedsOf(deletionFeeds...)
	feeds[nested.ID] = nested
	f.manager.SetFeeds(feeds)
	require.NoError(t, f.database.AddFeed(ctx, nested.ID, &model.Feed{ID: nested.ID, Title: nested.ID, Format: model.FormatAudio, Episodes: []*model.Episode{
		{ID: "e1", Title: "Nested", VideoURL: "https://example.com/nested", PubDate: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Status: model.EpisodePublished, Size: 5},
	}}))
	shared := filepath.Join(f.dataDir, "show", "inner", "e1.mp3")
	require.NoError(t, os.MkdirAll(filepath.Dir(shared), 0o755))
	require.NoError(t, os.WriteFile(shared, []byte("shared"), 0o644))
	assertDeletionBlocked(t, f, "show", "shared", "show/inner/e1.mp3")
	assert.Equal(t, neighbour, f.neighbourFiles(t), "the neighbour is never changed by a blocked deletion")
	_, err = os.Stat(shared)
	require.NoError(t, err, "a shared object is not deleted when deletion is blocked")
}

func TestFeedDeletionRefusesStalePlanWhenBlockerAppears(t *testing.T) {
	ctx := context.Background()
	f := newDeletionFixture(t)
	f.retire(t, "show")
	before := f.files(t)
	plan, err := f.deletion.DeletionPlan(ctx, "show")
	require.NoError(t, err)
	require.Empty(t, plan.Blockers)
	oldSeal, err := safeguard.Typed(plan, plan.Feed.ID)
	require.NoError(t, err)
	oldRequest := safeguard.Request{Token: oldSeal.Token, Confirm: plan.Feed.ID}

	staged := filepath.Join(f.dataDir, "show", "e1.mp3.tmp-555")
	require.NoError(t, os.WriteFile(staged, []byte("partial"), 0o644))

	var seen admin.FeedDeletionPlan
	_, err = f.deletion.DeleteFeed(ctx, "show", func(current admin.FeedDeletionPlan) error {
		seen = current
		seal, err := safeguard.Typed(current, current.Feed.ID)
		if err != nil {
			return err
		}
		return seal.Check(oldRequest)
	})
	require.ErrorIs(t, err, safeguard.ErrStale, "a blocker appearing after the plan makes it stale")
	require.NotEmpty(t, seen.Blockers)
	after := f.files(t)
	delete(after, "show/e1.mp3.tmp-555")
	assert.Equal(t, before, after, "a stale plan deletes no files")
	state, err := f.store.FeedLifecycle(ctx, "show")
	require.NoError(t, err)
	assert.False(t, state.Deleting())
	assert.Zero(t, f.deletedEvents(t))
	backups, err := f.vault.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, backups)

	fresh, err := safeguard.Typed(seen, seen.Feed.ID)
	require.NoError(t, err)
	_, err = f.deletion.DeleteFeed(ctx, "show", func(admin.FeedDeletionPlan) error {
		return fresh.Check(safeguard.Request{Token: fresh.Token, Confirm: "show"})
	})
	var blocked *admin.DeletionBlockedError
	require.ErrorAs(t, err, &blocked, "a fresh plan that lists a blocker still refuses to delete")
	_, err = os.Stat(staged)
	require.NoError(t, err)
}
