package main

import (
	"context"
	"errors"
	"testing"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/signal"
	"github.com/stretchr/testify/require"
)

type fakeSignalUpdater struct{ err error }

func (f fakeSignalUpdater) Update(context.Context, *feed.Config) error { return f.err }

type fakeSignalWriter struct {
	kinds []signal.Type
	feeds []string
}

func (f *fakeSignalWriter) EmitSignal(_ context.Context, kind signal.Type, feedID string) (signal.Event, error) {
	f.kinds = append(f.kinds, kind)
	f.feeds = append(f.feeds, feedID)
	return signal.Event{}, nil
}

func TestNotifyingUpdaterRecordsEachOutcome(t *testing.T) {
	writer := &fakeSignalWriter{}
	cfg := &feed.Config{ID: "one"}
	require.NoError(t, (notifyingUpdater{inner: fakeSignalUpdater{}, events: writer}).Update(context.Background(), cfg))
	failure := errors.New("update failed")
	require.ErrorIs(t, (notifyingUpdater{inner: fakeSignalUpdater{failure}, events: writer}).Update(context.Background(), cfg), failure)
	require.Equal(t, []signal.Type{signal.UpdateSucceeded, signal.UpdateFailed}, writer.kinds)
	require.Equal(t, []string{"one", "one"}, writer.feeds)
}
