package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/recovery"
	"github.com/mxpv/podsync/pkg/restoregate"
	"github.com/mxpv/podsync/services/update"
)

type restoreRecordingUpdater struct {
	mu   sync.Mutex
	runs []string
}

func (u *restoreRecordingUpdater) Update(_ context.Context, cfg *feed.Config) error {
	u.mu.Lock()
	u.runs = append(u.runs, cfg.ID)
	u.mu.Unlock()
	return nil
}

func (u *restoreRecordingUpdater) runIDs() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.runs...)
}

type restoreRuntimeFixture struct {
	dir        string
	vault      *recovery.Vault
	store      *mgmtstore.Store
	backup     recovery.Backup
	backupSHA  string
	gate       *restoregate.Gate
	scheduler  *update.Scheduler
	schedule   *feedSchedule
	reloader   *configReloader
	retirement *retirementController
	updater    *restoreRecordingUpdater
	reload     func(reason string) (feedChanges, error)
	reconcile  func(context.Context) error
}

func newRestoreRuntimeFixture(t *testing.T) *restoreRuntimeFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	key := filepath.Join(dir, "operator.txt")
	require.NoError(t, os.WriteFile(key, []byte(identity.String()+"\n"), 0o600))

	store, err := openManagementStore(ctx, filepath.Join(dir, "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.Import(ctx, "config.toml", []mgmtstore.ImportedFeed{{
		ID: "from-backup", Settings: `url = "https://example.com/from-backup"`,
	}}, "keep_last = 5\n"))
	require.NoError(t, store.CreateUser(ctx, "alice", "hash", "administrator"))

	noMedia := func(context.Context, func(int, int)) ([]archive.Object, error) { return nil, nil }
	vault, err := recovery.New(recovery.Config{
		Directory: filepath.Join(dir, "vault"), Recipient: identity.Recipient().String(), IdentityFile: key,
	}, store, noMedia)
	require.NoError(t, err)
	backup, err := vault.Create(ctx)
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(dir, "vault", backup.ID))
	require.NoError(t, err)
	sum := sha256.Sum256(data)

	// The live installation moved on after the backup: from-backup was deleted, live was added,
	// and a user was created.
	state, err := store.FeedLifecycle(ctx, "from-backup")
	require.NoError(t, err)
	state, err = store.SetFeedRetired(ctx, "from-backup", state.Revision, true)
	require.NoError(t, err)
	state, err = store.MarkFeedDeleting(ctx, "from-backup", state.Revision)
	require.NoError(t, err)
	require.NoError(t, store.DeleteFeed(ctx, "from-backup"))
	require.NoError(t, store.SaveManagement(ctx, mgmtstore.ManagementChanges{
		Upsert: []mgmtstore.FeedSettings{{ID: "live", Settings: `url = "https://example.com/live"`}},
	}))
	require.NoError(t, store.CreateUser(ctx, "bob", "hash", "administrator"))

	gate := restoregate.New()
	updater := &restoreRecordingUpdater{}
	scheduler := update.NewScheduler(updater, 1, 8)
	scheduler.SetRestoreGate(gate)
	schedule := newFeedSchedule(newFakeCron(), scheduler, false)
	schedule.SetRetirementReader(store)
	reloader := &configReloader{current: &Config{Feeds: map[string]*feed.Config{}}, schedule: schedule}
	controller := &retirementController{store: store, scheduler: scheduler, schedule: schedule, reloader: reloader}

	reload := func(reason string) (feedChanges, error) {
		records, err := store.Feeds(context.Background())
		if err != nil {
			return feedChanges{}, err
		}
		feeds := make(map[string]*feed.Config, len(records))
		for _, record := range records {
			feeds[record.ID] = &feed.Config{ID: record.ID, URL: "https://example.com/" + record.ID, UpdatePeriod: time.Hour}
		}
		reloader.mu.Lock()
		reloader.current = &Config{Feeds: feeds}
		reloader.mu.Unlock()
		return schedule.Apply(feeds)
	}
	// The initial startup schedule registers live without queueing an initial update.
	schedule.mu.Lock()
	schedule.stopped = map[string]bool{"live": true}
	schedule.mu.Unlock()
	_, err = reload("startup")
	require.NoError(t, err)
	require.NoError(t, controller.Reconcile(ctx))

	runCtx, cancel := context.WithCancel(ctx)
	t.Cleanup(func() {
		cancel()
		scheduler.Stop()
	})
	scheduler.Start(runCtx)

	return &restoreRuntimeFixture{
		dir: dir, vault: vault, store: store, backup: backup, backupSHA: hex.EncodeToString(sum[:]),
		gate: gate, scheduler: scheduler, schedule: schedule, reloader: reloader, retirement: controller,
		updater: updater, reload: reload, reconcile: controller.Reconcile,
	}
}

func (f *restoreRuntimeFixture) running(verify func(context.Context, recovery.Rehearsal) error) runningVault {
	return runningVault{
		Vault: f.vault, store: f.store, reload: f.reload, reconcile: f.reconcile,
		gate: f.gate, verify: verify,
	}
}

func feedIDsInStore(t *testing.T, store *mgmtstore.Store) []string {
	t.Helper()
	records, err := store.Feeds(context.Background())
	require.NoError(t, err)
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	return ids
}

func (f *restoreRuntimeFixture) scheduledIDs() []string {
	f.schedule.mu.Lock()
	ids := make([]string, 0, len(f.schedule.entries))
	for id := range f.schedule.entries {
		ids = append(ids, id)
	}
	f.schedule.mu.Unlock()
	return ids
}

func (f *restoreRuntimeFixture) backupExists(t *testing.T) {
	t.Helper()
	_, err := os.Stat(filepath.Join(f.dir, "vault", f.backup.ID))
	require.NoError(t, err, "the vault backup file stays after a restore or rollback")
}

func TestRunningVaultRestoreSuccessResumesWithoutCatchUp(t *testing.T) {
	ctx := context.Background()
	f := newRestoreRuntimeFixture(t)
	running := f.running(func(ctx context.Context, _ recovery.Rehearsal) error {
		return f.retirement.Verify(ctx)
	})

	_, err := running.Restore(ctx, f.backup.ID, f.backupSHA)
	require.NoError(t, err)
	f.backupExists(t)
	assert.False(t, f.store.Replacing(), "the admin API and management store are available again")
	assert.False(t, f.gate.Active(), "the restore gate released")

	_, err = f.store.UserByName(ctx, "alice")
	require.NoError(t, err)
	_, err = f.store.UserByName(ctx, "bob")
	require.Error(t, err, "the backup's management store is live")
	assert.Equal(t, []string{"from-backup"}, feedIDsInStore(t, f.store))
	assert.ElementsMatch(t, []string{"from-backup"}, f.scheduledIDs(), "the restored feed is scheduled and the old feed is gone")
	assert.Empty(t, f.updater.runIDs(), "restoring a feed starts no catch-up update")

	require.True(t, f.scheduler.Enqueue(&feed.Config{ID: "from-backup", URL: "https://example.com/from-backup"}))
	require.Eventually(t, func() bool {
		return len(f.updater.runIDs()) == 1
	}, time.Second, 5*time.Millisecond, "service resumes after the restore")
	assert.Equal(t, []string{"from-backup"}, f.updater.runIDs())
}

func TestRunningVaultRestoreVerificationFailureRollsBackAndResumes(t *testing.T) {
	ctx := context.Background()
	f := newRestoreRuntimeFixture(t)
	verificationErr := errors.New("injected post-cutover verification failure")
	running := f.running(func(context.Context, recovery.Rehearsal) error { return verificationErr })

	_, err := running.Restore(ctx, f.backup.ID, f.backupSHA)
	require.ErrorIs(t, err, verificationErr)
	require.ErrorIs(t, err, recovery.ErrRestoreRolledBack)
	assert.Contains(t, err.Error(), "live state was preserved")
	f.backupExists(t)

	_, err = f.store.UserByName(ctx, "alice")
	require.NoError(t, err)
	_, err = f.store.UserByName(ctx, "bob")
	require.NoError(t, err, "the pre-restore management store is live again")
	assert.Equal(t, []string{"live"}, feedIDsInStore(t, f.store))
	assert.ElementsMatch(t, []string{"live"}, f.scheduledIDs(), "the previous schedule is restored")
	assert.False(t, f.store.Replacing(), "rollback resumes the admin API")
	assert.False(t, f.gate.Active(), "rollback releases the restore gate")
	assert.Empty(t, f.updater.runIDs())

	aside, err := filepath.Glob(filepath.Join(f.dir, "management.db.rolled-back-restore-*"))
	require.NoError(t, err)
	assert.Len(t, aside, 1, "the discarded restored database is kept for inspection")

	require.True(t, f.scheduler.Enqueue(&feed.Config{ID: "live", URL: "https://example.com/live"}))
	require.Eventually(t, func() bool { return len(f.updater.runIDs()) == 1 }, time.Second, 5*time.Millisecond, "service resumes after rollback")
}

func TestRunningVaultRestoreRollsBackWhenReloadOrReconciliationFails(t *testing.T) {
	for name, configure := range map[string]func(*testing.T, *restoreRuntimeFixture, *runningVault, error){
		"reload": func(_ *testing.T, f *restoreRuntimeFixture, running *runningVault, failure error) {
			running.reload = func(reason string) (feedChanges, error) {
				if reason == "restore" {
					return feedChanges{}, failure
				}
				return f.reload(reason)
			}
		},
		"reconcile": func(_ *testing.T, f *restoreRuntimeFixture, running *runningVault, failure error) {
			running.verify = func(ctx context.Context, _ recovery.Rehearsal) error { return f.retirement.Verify(ctx) }
			failed := false
			running.reconcile = func(ctx context.Context) error {
				if !failed {
					failed = true
					return failure
				}
				return f.reconcile(ctx)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newRestoreRuntimeFixture(t)
			failure := errors.New("injected " + name + " failure")
			running := f.running(nil)
			configure(t, f, &running, failure)

			_, err := running.Restore(ctx, f.backup.ID, f.backupSHA)
			require.ErrorIs(t, err, failure)
			require.ErrorIs(t, err, recovery.ErrRestoreRolledBack)
			f.backupExists(t)
			assert.Equal(t, []string{"live"}, feedIDsInStore(t, f.store))
			assert.ElementsMatch(t, []string{"live"}, f.scheduledIDs())
			assert.False(t, f.store.Replacing())
			assert.False(t, f.gate.Active())
			assert.Empty(t, f.updater.runIDs())
		})
	}
}

func TestRunningVaultRestoreRollbackFailureLeavesMaintenance(t *testing.T) {
	ctx := context.Background()
	f := newRestoreRuntimeFixture(t)
	verificationErr := errors.New("injected verification failure")
	running := f.running(func(context.Context, recovery.Rehearsal) error { return verificationErr })
	normalReload := running.reload
	rollbackReloadErr := errors.New("injected previous configuration reload failure")
	running.reload = func(reason string) (feedChanges, error) {
		if reason == "restore rollback" {
			return feedChanges{}, rollbackReloadErr
		}
		return normalReload(reason)
	}

	_, err := running.Restore(ctx, f.backup.ID, f.backupSHA)
	require.ErrorIs(t, err, verificationErr)
	require.ErrorIs(t, err, recovery.ErrRestoreRollbackFailed)
	assert.Contains(t, err.Error(), "restart required")
	f.backupExists(t)
	assert.True(t, f.store.Replacing(), "maintenance remains until restart")
	assert.True(t, f.gate.Active(), "updates, downloads, hooks and webhooks stay paused until restart")
	assert.Empty(t, f.updater.runIDs())
}

func TestRunningVaultRehearsalHoldsRestoreGate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	key := filepath.Join(dir, "operator.txt")
	require.NoError(t, os.WriteFile(key, []byte(identity.String()+"\n"), 0o600))
	store, err := openManagementStore(ctx, filepath.Join(dir, "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	calls := 0
	inventory := func(context.Context, func(int, int)) ([]archive.Object, error) {
		calls++
		if calls == 2 {
			entered <- struct{}{}
			<-release
		}
		return nil, nil
	}
	vault, err := recovery.New(recovery.Config{
		Directory: filepath.Join(dir, "vault"), Recipient: identity.Recipient().String(), IdentityFile: key,
	}, store, inventory)
	require.NoError(t, err)
	backup, err := vault.Create(ctx)
	require.NoError(t, err)

	gate := restoregate.New()
	running := runningVault{
		Vault: vault, store: store, gate: gate,
		reload:    func(string) (feedChanges, error) { return feedChanges{}, nil },
		reconcile: func(context.Context) error { return nil },
	}
	done := make(chan error, 1)
	go func() {
		_, err := running.Rehearse(ctx, backup.ID)
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("rehearsal did not reach the inventory verification")
	}
	assert.True(t, gate.Active(), "scheduled updates, downloads, hooks and webhooks stay paused during rehearsal")
	close(release)
	require.NoError(t, <-done)
	assert.False(t, gate.Active(), "the gate releases after the rehearsal")
}
