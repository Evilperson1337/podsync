package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mxpv/podsync/pkg/mgmtstore"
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

func (c *retirementController) FeedLifecycles(ctx context.Context) ([]mgmtstore.FeedLifecycle, error) {
	return c.store.FeedLifecycles(ctx)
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
