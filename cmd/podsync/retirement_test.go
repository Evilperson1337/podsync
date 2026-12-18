package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/signal"
	"github.com/mxpv/podsync/services/admin"
	"github.com/mxpv/podsync/services/update"
	"github.com/stretchr/testify/require"
)

type heldRetirementUpdate struct {
	started chan struct{}
	release chan struct{}
}

func (u *heldRetirementUpdate) Update(ctx context.Context, _ *feed.Config) error {
	select {
	case u.started <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-u.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func retirementFixture(t *testing.T, cfg *feed.Config, updater update.FeedUpdater) (*mgmtstore.Store, *update.Scheduler, *feedSchedule, *retirementController, context.CancelFunc) {
	t.Helper()
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.Import(ctx, "config.toml", []mgmtstore.ImportedFeed{{ID: cfg.ID, Settings: `url = "https://example.com/feed"`}}, ""))
	scheduler := update.NewScheduler(updater, 1, 2)
	cron := newFakeCron()
	schedule := newFeedSchedule(cron, scheduler, false)
	schedule.SetRetirementReader(store)
	reloader := &configReloader{current: &Config{Feeds: map[string]*feed.Config{cfg.ID: cfg}}}
	controller := &retirementController{store: store, scheduler: scheduler, schedule: schedule, reloader: reloader}
	runCtx, cancel := context.WithCancel(ctx)
	scheduler.Start(runCtx)
	t.Cleanup(func() { cancel(); scheduler.Stop() })
	return store, scheduler, schedule, controller, cancel
}

func TestRetireWaitsForActiveRunBeforeRemovingSchedule(t *testing.T) {
	for _, restoreBeforeFinish := range []bool{false, true} {
		name := "retired"
		if restoreBeforeFinish {
			name = "restored before finish"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", CronSchedule: "0 3 * * *"}
			updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
			_, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
			_, err := schedule.Apply(feedsOf(cfg))
			require.NoError(t, err)
			require.True(t, scheduler.Enqueue(cfg))
			select {
			case <-updater.started:
			case <-time.After(time.Second):
				t.Fatal("update did not start")
			}
			retired, err := controller.SetFeedRetired(ctx, cfg.ID, 1, true)
			require.NoError(t, err)
			require.True(t, retired.Retired())
			require.True(t, scheduler.Blocked(cfg.ID))
			_, scheduled := schedule.Lookup(cfg.ID)
			require.True(t, scheduled, "active update keeps its schedule until completion")
			if restoreBeforeFinish {
				restored, err := controller.SetFeedRetired(ctx, cfg.ID, 2, false)
				require.NoError(t, err)
				require.True(t, scheduler.Blocked(cfg.ID), "restore lands paused and unpublished, still stopped")
				require.True(t, restored.Paused())
				require.True(t, restored.Unpublished())
				_, err = controller.ApplyFeedAction(ctx, cfg.ID, restored.Revision, mgmtstore.ActionResume)
				require.NoError(t, err)
				require.False(t, scheduler.Blocked(cfg.ID))
			}
			close(updater.release)
			require.Eventually(t, func() bool { return !scheduler.InFlightFeed(cfg.ID) }, time.Second, time.Millisecond)
			require.Eventually(t, func() bool {
				_, scheduled := schedule.Lookup(cfg.ID)
				return scheduled == restoreBeforeFinish
			}, time.Second, time.Millisecond)
		})
	}
}

func TestRestoreAddsEditedScheduleWithoutInitialUpdate(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", UpdatePeriod: time.Hour}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
	_, err := store.SetFeedRetired(ctx, cfg.ID, 1, true)
	require.NoError(t, err)
	scheduler.Retire(cfg.ID, nil)
	_, err = schedule.Apply(feedsOf(cfg))
	require.NoError(t, err)
	require.Equal(t, 0, scheduler.QueueDepth())
	_, scheduled := schedule.Lookup(cfg.ID)
	require.False(t, scheduled)

	edited := *cfg
	edited.UpdatePeriod = 2 * time.Hour
	controller.reloader.mu.Lock()
	controller.reloader.current.Feeds[cfg.ID] = &edited
	controller.reloader.mu.Unlock()
	_, err = schedule.Apply(feedsOf(&edited))
	require.NoError(t, err)
	_, scheduled = schedule.Lookup(cfg.ID)
	require.False(t, scheduled, "editing a retired feed must not schedule it")

	restored, err := controller.SetFeedRetired(ctx, cfg.ID, 2, false)
	require.NoError(t, err)
	require.True(t, restored.Paused())
	require.True(t, restored.Unpublished())
	_, scheduled = schedule.Lookup(cfg.ID)
	require.False(t, scheduled, "restore lands paused and unpublished, so it stays unscheduled")
	_, err = controller.ApplyFeedAction(ctx, cfg.ID, restored.Revision, mgmtstore.ActionResume)
	require.NoError(t, err)
	entry, scheduled := schedule.Lookup(cfg.ID)
	require.True(t, scheduled)
	require.Equal(t, "@every 2h0m0s", entry.Spec)
	require.Zero(t, scheduler.QueueDepth(), "resume must not queue a catch-up run")
	select {
	case <-updater.started:
		t.Fatal("resume started an update")
	default:
	}
}

func TestPauseAndArchiveStopScheduleAndResumeWithoutBacklog(t *testing.T) {
	for _, action := range []mgmtstore.FeedAction{mgmtstore.ActionPause, mgmtstore.ActionArchive} {
		t.Run(string(action), func(t *testing.T) {
			ctx := context.Background()
			cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", CronSchedule: "0 3 * * *"}
			updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
			_, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
			_, err := schedule.Apply(feedsOf(cfg))
			require.NoError(t, err)
			_, scheduled := schedule.Lookup(cfg.ID)
			require.True(t, scheduled)

			state, err := controller.ApplyFeedAction(ctx, cfg.ID, 1, action)
			require.NoError(t, err)
			require.True(t, state.Stopped())
			require.True(t, scheduler.Blocked(cfg.ID))
			_, scheduled = schedule.Lookup(cfg.ID)
			require.False(t, scheduled)

			// Resume clears the scheduling stop and adds the schedule without a catch-up run.
			state, err = controller.ApplyFeedAction(ctx, cfg.ID, state.Revision, mgmtstore.ActionResume)
			require.NoError(t, err)
			require.False(t, state.Stopped())
			require.False(t, scheduler.Blocked(cfg.ID))
			entry, scheduled := schedule.Lookup(cfg.ID)
			require.True(t, scheduled)
			require.Equal(t, "0 3 * * *", entry.Spec)
			require.Zero(t, scheduler.QueueDepth(), "resume must not queue an initial run")
			select {
			case <-updater.started:
				t.Fatal("resume started an update")
			default:
			}

			// A stale revision cannot resume again.
			_, err = controller.ApplyFeedAction(ctx, cfg.ID, state.Revision-1, action)
			require.ErrorIs(t, err, mgmtstore.ErrRevisionConflict)
		})
	}
}

func TestRestoreLandsPausedUnpublishedAndRepublishRestoresSavedOPML(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", CronSchedule: "0 3 * * *", OPML: true}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	_, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
	var refreshed []mgmtstore.FeedAction
	controller.afterPublicationChange = func(_ context.Context, action mgmtstore.FeedAction, _ mgmtstore.FeedLifecycle) error {
		refreshed = append(refreshed, action)
		return nil
	}
	_, err := schedule.Apply(feedsOf(cfg))
	require.NoError(t, err)
	state, err := controller.ApplyFeedAction(ctx, cfg.ID, 1, mgmtstore.ActionRetire)
	require.NoError(t, err)
	require.True(t, scheduler.Blocked(cfg.ID))

	restored, err := controller.ApplyFeedAction(ctx, cfg.ID, state.Revision, mgmtstore.ActionRestore)
	require.NoError(t, err)
	require.False(t, restored.Retired())
	require.True(t, restored.Paused())
	require.True(t, restored.Unpublished())
	require.NotNil(t, restored.SavedOPML)
	require.True(t, *restored.SavedOPML)
	require.True(t, scheduler.Blocked(cfg.ID), "restore stays blocked while paused")
	_, scheduled := schedule.Lookup(cfg.ID)
	require.False(t, scheduled)
	require.Equal(t, []mgmtstore.FeedAction{mgmtstore.ActionRestore}, refreshed)

	resumed, err := controller.ApplyFeedAction(ctx, cfg.ID, restored.Revision, mgmtstore.ActionResume)
	require.NoError(t, err)
	require.False(t, resumed.Stopped())
	require.True(t, resumed.Unpublished(), "resume does not republish")
	require.False(t, scheduler.Blocked(cfg.ID))
	_, scheduled = schedule.Lookup(cfg.ID)
	require.True(t, scheduled)

	republished, err := controller.ApplyFeedAction(ctx, cfg.ID, resumed.Revision, mgmtstore.ActionRepublish)
	require.NoError(t, err)
	require.False(t, republished.Unpublished())
	require.NotNil(t, republished.SavedOPML)
	require.True(t, *republished.SavedOPML)
	require.Equal(t, []mgmtstore.FeedAction{mgmtstore.ActionRestore, mgmtstore.ActionRepublish}, refreshed)
	require.Zero(t, scheduler.QueueDepth())
}

func TestUnpublishDoesNotStopScheduling(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", UpdatePeriod: time.Hour}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
	_, err := schedule.Apply(feedsOf(cfg))
	require.NoError(t, err)
	state, err := controller.ApplyFeedAction(ctx, cfg.ID, 1, mgmtstore.ActionUnpublish)
	require.NoError(t, err)
	require.True(t, state.Unpublished())
	require.False(t, scheduler.Blocked(cfg.ID))
	_, scheduled := schedule.Lookup(cfg.ID)
	require.True(t, scheduled)
	events, err := store.ListSignals(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, signal.FeedUnpublished, events[0].Type)
}

func TestStartupReconcileRepairsPausedArchivedAndRestoredFeeds(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		arrange func(t *testing.T, store *mgmtstore.Store, scheduler *update.Scheduler, schedule *feedSchedule, cfg *feed.Config)
	}{
		{"pause committed, gate and schedule kept", func(t *testing.T, store *mgmtstore.Store, _ *update.Scheduler, schedule *feedSchedule, cfg *feed.Config) {
			_, err := schedule.Apply(feedsOf(cfg))
			require.NoError(t, err)
			_, err = store.ApplyFeedAction(ctx, cfg.ID, 1, mgmtstore.ActionPause)
			require.NoError(t, err)
		}},
		{"archive committed, gate open", func(t *testing.T, store *mgmtstore.Store, _ *update.Scheduler, schedule *feedSchedule, cfg *feed.Config) {
			_, err := schedule.Apply(feedsOf(cfg))
			require.NoError(t, err)
			_, err = store.ApplyFeedAction(ctx, cfg.ID, 1, mgmtstore.ActionArchive)
			require.NoError(t, err)
		}},
		{"restore committed, gate and schedule open", func(t *testing.T, store *mgmtstore.Store, scheduler *update.Scheduler, schedule *feedSchedule, cfg *feed.Config) {
			_, err := schedule.Apply(feedsOf(cfg))
			require.NoError(t, err)
			_, err = store.ApplyFeedAction(ctx, cfg.ID, 1, mgmtstore.ActionRetire)
			require.NoError(t, err)
			_, err = store.ApplyFeedAction(ctx, cfg.ID, 2, mgmtstore.ActionRestore)
			require.NoError(t, err)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", CronSchedule: "0 3 * * *"}
			updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
			store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
			tc.arrange(t, store, scheduler, schedule, cfg)
			before := signalCounts(t, store)
			for run := 0; run < 2; run++ {
				require.NoError(t, controller.Reconcile(ctx))
				require.True(t, scheduler.Blocked(cfg.ID), "run %d", run)
				_, scheduled := schedule.Lookup(cfg.ID)
				require.False(t, scheduled, "run %d", run)
				after := signalCounts(t, store)
				require.Equal(t, 1, after[signal.FeedStateCorrected], "run %d records exactly one correction", run)
				for _, kind := range []signal.Type{signal.FeedPaused, signal.FeedArchived, signal.FeedRetired, signal.FeedRestored} {
					require.Equal(t, before[kind], after[kind], "lifecycle event %s is not repeated", kind)
				}
			}
			require.Zero(t, scheduler.QueueDepth())
		})
	}
}

func TestStartupReconcileLeavesUnpublishedFeedScheduled(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", CronSchedule: "0 3 * * *"}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
	_, err := schedule.Apply(feedsOf(cfg))
	require.NoError(t, err)
	_, err = store.ApplyFeedAction(ctx, cfg.ID, 1, mgmtstore.ActionUnpublish)
	require.NoError(t, err)
	require.NoError(t, controller.Reconcile(ctx))
	require.False(t, scheduler.Blocked(cfg.ID))
	_, scheduled := schedule.Lookup(cfg.ID)
	require.True(t, scheduled, "publication state is independent of scheduling")
	require.Zero(t, signalCounts(t, store)[signal.FeedStateCorrected])
}

func TestRetiringLastFeedLeavesRuntimeAvailableWithoutSchedules(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{ID: "only", URL: "https://example.com/feed", CronSchedule: "0 3 * * *"}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
	_, err := schedule.Apply(feedsOf(cfg))
	require.NoError(t, err)
	_, err = controller.SetFeedRetired(ctx, cfg.ID, 1, true)
	require.NoError(t, err)
	_, scheduled := schedule.Lookup(cfg.ID)
	require.False(t, scheduled)
	require.Zero(t, scheduler.QueueDepth())
	require.True(t, scheduler.Blocked(cfg.ID))
	require.Len(t, controller.reloader.Current().Feeds, 1, "admin runtime retains the feed for restore")
	states, err := store.FeedLifecycles(ctx)
	require.NoError(t, err)
	require.Len(t, states, 1)
	require.True(t, states[0].Retired())
}

func TestRestoreReportsStateSavedWhenScheduleCannotApply(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", CronSchedule: "invalid cron"}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
	_, err := store.SetFeedRetired(ctx, cfg.ID, 1, true)
	require.NoError(t, err)
	scheduler.Retire(cfg.ID, nil)
	_, err = schedule.Apply(feedsOf(cfg))
	require.NoError(t, err, "retired feeds need no valid cron entry")

	restored, err := controller.SetFeedRetired(ctx, cfg.ID, 2, false)
	require.NoError(t, err, "restore keeps the feed paused, so it needs no valid cron entry yet")
	require.False(t, restored.Retired())
	require.True(t, restored.Paused())
	state, err := controller.ApplyFeedAction(ctx, cfg.ID, restored.Revision, mgmtstore.ActionResume)
	require.Error(t, err)
	require.True(t, errors.Is(err, admin.ErrRetirementSchedule))
	require.False(t, state.Paused(), "the resume state was committed even though scheduling failed")
	require.True(t, state.Unpublished())
	stored, err := store.FeedLifecycle(ctx, cfg.ID)
	require.NoError(t, err)
	require.Equal(t, state, stored)
	_, scheduled := schedule.Lookup(cfg.ID)
	require.False(t, scheduled)
}

func signalCounts(t *testing.T, store *mgmtstore.Store) map[signal.Type]int {
	t.Helper()
	events, err := store.ListSignals(context.Background(), 200)
	require.NoError(t, err)
	counts := map[signal.Type]int{}
	for _, event := range events {
		counts[event.Type]++
	}
	return counts
}

// Each case leaves the runtime as a process would hold it when it stopped between the store
// commit and the runtime change. Reconcile must repair it once and record one correction.
func TestStartupReconcileRepairsInterruptedLifecycleChange(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		retired bool
		// An explicit schedule has no initial update, so a held run cannot keep the entry.
		cron    string
		arrange func(t *testing.T, store *mgmtstore.Store, scheduler *update.Scheduler, schedule *feedSchedule, cfg *feed.Config)
	}{
		{"retire committed, schedule and gate kept", true, "0 3 * * *", func(t *testing.T, store *mgmtstore.Store, _ *update.Scheduler, schedule *feedSchedule, cfg *feed.Config) {
			_, err := schedule.Apply(feedsOf(cfg))
			require.NoError(t, err)
			_, err = store.SetFeedRetired(ctx, cfg.ID, 1, true)
			require.NoError(t, err)
		}},
		{"retire committed, gate open", true, "0 3 * * *", func(t *testing.T, store *mgmtstore.Store, _ *update.Scheduler, schedule *feedSchedule, cfg *feed.Config) {
			_, err := store.SetFeedRetired(ctx, cfg.ID, 1, true)
			require.NoError(t, err)
			_, err = schedule.Apply(feedsOf(cfg))
			require.NoError(t, err)
		}},
		{"resume committed, gate and schedule still stopped", false, "", func(t *testing.T, store *mgmtstore.Store, scheduler *update.Scheduler, schedule *feedSchedule, cfg *feed.Config) {
			_, err := store.SetFeedRetired(ctx, cfg.ID, 1, true)
			require.NoError(t, err)
			scheduler.Retire(cfg.ID, nil)
			_, err = schedule.Apply(feedsOf(cfg))
			require.NoError(t, err)
			restored, err := store.SetFeedRetired(ctx, cfg.ID, 2, false)
			require.NoError(t, err)
			_, err = store.ApplyFeedAction(ctx, cfg.ID, restored.Revision, mgmtstore.ActionResume)
			require.NoError(t, err)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", UpdatePeriod: time.Hour, CronSchedule: tc.cron}
			updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
			store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
			tc.arrange(t, store, scheduler, schedule, cfg)
			before := signalCounts(t, store)
			require.Zero(t, before[signal.FeedStateCorrected])

			for run := 0; run < 2; run++ {
				require.NoError(t, controller.Reconcile(ctx))
				require.Equal(t, tc.retired, scheduler.Blocked(cfg.ID), "run %d", run)
				_, scheduled := schedule.Lookup(cfg.ID)
				require.Equal(t, !tc.retired, scheduled, "run %d", run)
				after := signalCounts(t, store)
				require.Equal(t, 1, after[signal.FeedStateCorrected], "run %d records exactly one correction", run)
				require.Equal(t, before[signal.FeedRetired], after[signal.FeedRetired], "lifecycle events are not repeated")
				require.Equal(t, before[signal.FeedRestored], after[signal.FeedRestored], "lifecycle events are not repeated")
			}
			require.Zero(t, scheduler.QueueDepth(), "a repair must not queue a run")
			select {
			case <-updater.started:
				t.Fatal("a repair started an update")
			default:
			}
		})
	}
}

// A restart builds the gate and schedule from the store, so nothing needs correcting.
func TestStartupReconcileAfterCleanStartRecordsNothing(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{ID: "one", URL: "https://example.com/feed", CronSchedule: "0 3 * * *"}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	store, scheduler, schedule, controller, _ := retirementFixture(t, cfg, updater)
	_, err := store.SetFeedRetired(ctx, cfg.ID, 1, true)
	require.NoError(t, err)
	retired, err := store.RetiredFeedIDs(ctx)
	require.NoError(t, err)
	for id := range retired {
		scheduler.Retire(id, nil)
	}
	require.NoError(t, controller.Reconcile(ctx))
	require.True(t, scheduler.Blocked(cfg.ID))
	_, scheduled := schedule.Lookup(cfg.ID)
	require.False(t, scheduled)
	require.Zero(t, signalCounts(t, store)[signal.FeedStateCorrected])
}

func TestStartupReconcileWarnsWhenEveryFeedIsRetired(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{ID: "only", URL: "https://example.com/feed", CronSchedule: "0 3 * * *"}
	updater := &heldRetirementUpdate{started: make(chan struct{}, 1), release: make(chan struct{})}
	store, scheduler, _, controller, _ := retirementFixture(t, cfg, updater)
	hook := logtest.NewGlobal()
	require.NoError(t, controller.Reconcile(ctx))
	for _, entry := range hook.AllEntries() {
		require.NotContains(t, entry.Message, "Every feed is retired")
	}
	_, err := store.SetFeedRetired(ctx, cfg.ID, 1, true)
	require.NoError(t, err)
	scheduler.Retire(cfg.ID, nil)
	hook.Reset()
	require.NoError(t, controller.Reconcile(ctx))
	warned := false
	for _, entry := range hook.AllEntries() {
		warned = warned || (entry.Level == logrus.WarnLevel && strings.Contains(entry.Message, "Every feed is retired"))
	}
	require.True(t, warned)
}
