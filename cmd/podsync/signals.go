package main

import (
	"context"
	"errors"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/signal"
	"github.com/mxpv/podsync/services/update"
	log "github.com/sirupsen/logrus"
)

type signalWriter interface {
	EmitSignal(context.Context, signal.Type, string) (signal.Event, error)
}
type signalFeedUpdater interface {
	Update(context.Context, *feed.Config) error
}

type notifyingUpdater struct {
	inner  signalFeedUpdater
	events signalWriter
}

func (n notifyingUpdater) Update(ctx context.Context, cfg *feed.Config) error {
	err := n.inner.Update(ctx, cfg)
	if !errors.Is(err, update.ErrRestorePaused) {
		emitUpdateSignal(ctx, n.events, cfg.ID, err)
	}
	return err
}

// The scheduler invokes the updater before acquiring its finish lock. A failed
// notification write is logged without changing the feed update outcome.
func emitUpdateSignal(ctx context.Context, writer signalWriter, feedID string, updateErr error) {
	if ctx.Err() != nil {
		return
	}
	kind := signal.UpdateSucceeded
	if updateErr != nil {
		kind = signal.UpdateFailed
	}
	if _, err := writer.EmitSignal(ctx, kind, feedID); err != nil {
		log.WithError(err).WithField("feed_id", feedID).Error("failed to record update signal")
	}
}
