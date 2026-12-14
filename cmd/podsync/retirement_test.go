package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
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
				_, err = controller.SetFeedRetired(ctx, cfg.ID, 2, false)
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

	_, err = controller.SetFeedRetired(ctx, cfg.ID, 2, false)
	require.NoError(t, err)
	entry, scheduled := schedule.Lookup(cfg.ID)
	require.True(t, scheduled)
	require.Equal(t, "@every 2h0m0s", entry.Spec)
	require.Zero(t, scheduler.QueueDepth(), "restore must not queue a catch-up run")
	select {
	case <-updater.started:
		t.Fatal("restore started an update")
	default:
	}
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

	state, err := controller.SetFeedRetired(ctx, cfg.ID, 2, false)
	require.Error(t, err)
	require.True(t, errors.Is(err, admin.ErrRetirementSchedule))
	require.False(t, state.Retired(), "the state was committed even though scheduling failed")
	stored, err := store.FeedLifecycle(ctx, cfg.ID)
	require.NoError(t, err)
	require.Equal(t, state, stored)
	_, scheduled := schedule.Lookup(cfg.ID)
	require.False(t, scheduled)
}
