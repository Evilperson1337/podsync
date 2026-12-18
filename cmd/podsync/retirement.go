package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/signal"
	"github.com/mxpv/podsync/services/admin"
	"github.com/mxpv/podsync/services/update"
)

// retirementController serializes lifecycle changes with their runtime schedule
// changes. The management store is authoritative after a restart.
type retirementController struct {
	mu        sync.Mutex
	store     *mgmtstore.Store
	scheduler *update.Scheduler
	schedule  *feedSchedule
	reloader  *configReloader
}

// lifecycleCorrection is one feed whose runtime disagreed with its stored state.
type lifecycleCorrection struct {
	id       string
	retired  bool
	gate     bool // the update gate was open for a retired feed, or closed for an active one
	schedule bool // a retired feed had a cron entry, or an active feed was withheld as retired
}

// Reconcile makes the scheduler gate and the cron schedule agree with the stored
// lifecycle of every feed: a retired feed is blocked and unscheduled, an active
// one is open and scheduled. Startup derives both from the store, so a clean start
// corrects nothing; a second run after a repair corrects nothing either. Each
// corrected feed gets one feed_state_corrected event.
func (c *retirementController) Reconcile(ctx context.Context) error {
	c.mu.Lock()
	states, err := c.store.FeedLifecycles(ctx)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	feeds := c.reloader.Current().Feeds
	var corrections []lifecycleCorrection
	active := len(feeds)
	for _, state := range states {
		_, configured := feeds[state.ID]
		_, scheduled := c.schedule.Lookup(state.ID)
		blocked := c.scheduler.Blocked(state.ID)
		fix := lifecycleCorrection{id: state.ID, retired: state.Retired()}
		if state.Retired() {
			if configured {
				active--
			}
			fix.gate, fix.schedule = !blocked, scheduled
			if fix.gate {
				id := state.ID
				c.scheduler.Retire(id, func() { c.schedule.RemoveIfRetired(id) })
			}
		} else {
			fix.gate, fix.schedule = blocked, configured && c.schedule.Retired(state.ID)
			if fix.gate {
				c.scheduler.Restore(state.ID)
			}
		}
		if fix.gate || fix.schedule {
			corrections = append(corrections, fix)
		}
	}
	c.mu.Unlock()

	// Apply reads the store again, so a lifecycle change committed after the unlock
	// is kept. Initial enqueues can wait on a full queue, so they run unlocked.
	_, applyErr := c.schedule.Apply(feeds)
	for _, fix := range corrections {
		log.WithFields(log.Fields{"feed_id": fix.id, "retired": fix.retired, "gate": fix.gate, "schedule": fix.schedule}).
			Warn("feed state corrected to match the management database")
		if _, err := c.store.EmitSignal(ctx, signal.FeedStateCorrected, fix.id); err != nil {
			log.WithError(err).WithField("feed_id", fix.id).Error("failed to record a feed state correction")
		}
	}
	if len(feeds) > 0 && active == 0 {
		log.Warn("Every feed is retired, so no feed will update. Restore one in Sunset Desk in the admin interface.")
	}
	return applyErr
}

func (c *retirementController) FeedLifecycles(ctx context.Context) ([]mgmtstore.FeedLifecycle, error) {
	return c.store.FeedLifecycles(ctx)
}

// Verify checks that the running configuration, scheduler gate and cron schedule agree with the
// stored feed lifecycles without changing anything. A restore cutover calls Reconcile first and
// then Verify; a disagreement means the restored runtime did not reconcile and triggers rollback.
func (c *retirementController) Verify(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	states, err := c.store.FeedLifecycles(ctx)
	if err != nil {
		return err
	}
	current := c.reloader.Current()
	if current == nil {
		return fmt.Errorf("no running configuration is loaded")
	}
	stored := make(map[string]mgmtstore.FeedLifecycle, len(states))
	for _, state := range states {
		stored[state.ID] = state
		_, configured := current.Feeds[state.ID]
		_, scheduled := c.schedule.Lookup(state.ID)
		blocked := c.scheduler.Blocked(state.ID)
		if state.Retired() {
			if scheduled {
				return fmt.Errorf("retired feed %q still has a schedule", state.ID)
			}
			if configured && !blocked {
				return fmt.Errorf("retired feed %q is not blocked", state.ID)
			}
			continue
		}
		if blocked {
			return fmt.Errorf("active feed %q is blocked", state.ID)
		}
		if configured && !scheduled {
			return fmt.Errorf("active feed %q is not scheduled", state.ID)
		}
	}
	for id := range current.Feeds {
		if _, ok := stored[id]; !ok {
			return fmt.Errorf("configured feed %q has no stored lifecycle", id)
		}
	}
	return nil
}

func (c *retirementController) FeedLifecycle(ctx context.Context, id string) (mgmtstore.FeedLifecycle, error) {
	return c.store.FeedLifecycle(ctx, id)
}

func (c *retirementController) SetFeedRetired(ctx context.Context, id string, expected int64, retire bool) (mgmtstore.FeedLifecycle, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	feeds := c.reloader.Current().Feeds
	var state mgmtstore.FeedLifecycle
	var err error
	if retire {
		_, err = c.scheduler.RetireAfter(id, func() error {
			state, err = c.store.SetFeedRetired(ctx, id, expected, true)
			if errors.Is(err, mgmtstore.ErrCommitUncertain) {
				// A failed Commit can still have persisted. Resolve it while the
				// scheduler lock excludes a new update start.
				readCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				current, readErr := c.store.FeedLifecycle(readCtx, id)
				if readErr != nil {
					return fmt.Errorf("%w: %v; read: %v", update.ErrRetirementUncertain, err, readErr)
				}
				if current.Retired() && current.Revision > expected {
					state = current
					return nil
				}
			}
			return err
		}, func() { c.schedule.RemoveIfRetired(id) })
	} else {
		state, err = c.store.SetFeedRetired(ctx, id, expected, false)
		if errors.Is(err, mgmtstore.ErrCommitUncertain) {
			readCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			current, readErr := c.store.FeedLifecycle(readCtx, id)
			if readErr != nil {
				return mgmtstore.FeedLifecycle{}, fmt.Errorf("%w: %v; read: %v", update.ErrRetirementUncertain, err, readErr)
			}
			if !current.Retired() && current.Revision > expected {
				state, err = current, nil
			}
		}
	}
	if err != nil {
		return mgmtstore.FeedLifecycle{}, err
	}
	if !retire {
		// Apply first so a cron tick cannot queue an immediate update during restore.
		defer c.scheduler.Restore(id)
	}
	_, err = c.schedule.Apply(feeds)
	if err != nil {
		return state, fmt.Errorf("%w: %v", admin.ErrRetirementSchedule, err)
	}
	return state, err
}
