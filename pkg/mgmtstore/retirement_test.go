package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mxpv/podsync/pkg/signal"
	"github.com/stretchr/testify/require"
)

func TestFeedRetirementPersistsStateAndSignalTogether(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := Open(ctx, path)
	require.NoError(t, err)
	require.NoError(t, store.Import(ctx, "config.toml", []ImportedFeed{{ID: "one", Settings: `url = "https://example.com/one"`}}, ""))

	retired, err := store.SetFeedRetired(ctx, "one", 1, true)
	require.NoError(t, err)
	require.Equal(t, int64(2), retired.Revision)
	require.True(t, retired.Retired())
	require.ErrorIs(t, mustTransition(store, ctx, "one", 1, false), ErrRevisionConflict)
	require.ErrorIs(t, mustTransition(store, ctx, "one", 2, true), ErrFeedAlreadyRetired)

	records, err := store.Feeds(ctx)
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, `url = "https://example.com/one"`, records[0].Settings)
	require.Equal(t, retired.RetiredAt, records[0].RetiredAt)
	events, err := store.ListSignals(ctx, 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, signal.FeedRetired, events[0].Type)
	var pointers int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE kind = 'signal.event'`).Scan(&pointers))
	require.Equal(t, 1, pointers)
	require.NoError(t, store.Close())

	store, _, err = Open(ctx, path)
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	state, err := store.FeedLifecycle(ctx, "one")
	require.NoError(t, err)
	require.Equal(t, retired, state)
	restored, err := store.SetFeedRetired(ctx, "one", 2, false)
	require.NoError(t, err)
	require.Equal(t, int64(3), restored.Revision)
	require.False(t, restored.Retired())
	events, err = store.ListSignals(ctx, 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.Equal(t, signal.FeedRestored, events[0].Type)
}

func TestRetirementOutboxFailureRollsBackFeedState(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	require.NoError(t, store.Import(ctx, "config.toml", []ImportedFeed{{ID: "one", Settings: `url = "https://example.com/one"`}}, ""))
	_, err = store.db().ExecContext(ctx, `CREATE TRIGGER refuse_retirement_outbox BEFORE INSERT ON outbox WHEN NEW.kind = 'signal.event' BEGIN SELECT RAISE(FAIL, 'refused'); END`)
	require.NoError(t, err)
	_, err = store.SetFeedRetired(ctx, "one", 1, true)
	require.Error(t, err)
	state, err := store.FeedLifecycle(ctx, "one")
	require.NoError(t, err)
	require.Equal(t, int64(1), state.Revision)
	require.False(t, state.Retired())
	events, err := store.ListSignals(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, events)
}

func mustTransition(store *Store, ctx context.Context, id string, revision int64, retire bool) error {
	_, err := store.SetFeedRetired(ctx, id, revision, retire)
	return err
}
