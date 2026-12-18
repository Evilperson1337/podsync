package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mxpv/podsync/pkg/signal"
	"github.com/stretchr/testify/assert"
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

func TestFeedLifecycleFlagsAreIndependentAndPreserveIdentityAndOPML(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := Open(ctx, path)
	require.NoError(t, err)
	const settings = "url = \"https://example.com/one\"\nopml = true"
	require.NoError(t, store.Import(ctx, "config.toml", []ImportedFeed{{ID: "one", Settings: settings}}, ""))

	next := func(revision int64, action FeedAction, opml bool) FeedLifecycle {
		t.Helper()
		state, err := store.ApplyFeedActionWithPreference(ctx, "one", revision, action, opml)
		require.NoError(t, err, string(action))
		return state
	}

	state := next(1, ActionUnpublish, true)
	require.Equal(t, int64(2), state.Revision)
	assert.True(t, state.Unpublished())
	assert.False(t, state.Paused())
	assert.False(t, state.Archived())
	assert.False(t, state.Retired())
	require.NotNil(t, state.SavedOPML)
	assert.True(t, *state.SavedOPML)
	assert.False(t, state.OPMLIncluded(true))
	records, err := store.Feeds(ctx)
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, settings, records[0].Settings, "configuration identity and settings are preserved")

	state = next(state.Revision, ActionRepublish, true)
	assert.False(t, state.Unpublished())
	require.NotNil(t, state.SavedOPML)
	assert.True(t, *state.SavedOPML)
	assert.True(t, state.OPMLIncluded(false), "saved preference wins over the configured value after republish")

	state = next(state.Revision, ActionPause, true)
	assert.True(t, state.Paused())
	assert.False(t, state.Archived())
	assert.True(t, state.Stopped())
	assert.False(t, state.Unpublished())

	state = next(state.Revision, ActionArchive, true)
	assert.True(t, state.Archived())
	assert.True(t, state.Paused(), "archive is independent of pause")
	assert.True(t, state.Stopped())

	state = next(state.Revision, ActionResume, true)
	assert.False(t, state.Paused())
	assert.False(t, state.Archived())
	assert.False(t, state.Stopped())
	assert.False(t, state.Unpublished())

	state = next(state.Revision, ActionRetire, true)
	assert.True(t, state.Retired())
	assert.False(t, state.Unpublished(), "retire keeps the published bytes by default")

	state = next(state.Revision, ActionRestore, true)
	assert.False(t, state.Retired())
	assert.True(t, state.Paused())
	assert.True(t, state.Unpublished())
	require.NotNil(t, state.SavedOPML)
	assert.True(t, *state.SavedOPML)
	assert.True(t, state.Stopped(), "restore stays paused and unpublished")

	// Revision checks and availability errors.
	_, err = store.ApplyFeedAction(ctx, "one", 1, ActionResume)
	assert.ErrorIs(t, err, ErrRevisionConflict)
	_, err = store.ApplyFeedAction(ctx, "one", state.Revision, ActionPause)
	assert.ErrorIs(t, err, ErrFeedAlreadyPaused)
	_, err = store.ApplyFeedAction(ctx, "one", state.Revision, ActionUnpublish)
	assert.ErrorIs(t, err, ErrFeedAlreadyUnpublished)

	events, err := store.ListSignals(ctx, 50)
	require.NoError(t, err)
	got := make([]string, 0, len(events))
	for _, event := range events {
		got = append(got, string(event.Type))
	}
	assert.ElementsMatch(t, []string{
		string(signal.FeedUnpublished), string(signal.FeedRepublished), string(signal.FeedPaused),
		string(signal.FeedArchived), string(signal.FeedResumed), string(signal.FeedRetired), string(signal.FeedRestored),
	}, got)
	var pointers int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE kind = 'signal.event'`).Scan(&pointers))
	assert.Equal(t, len(events), pointers, "every lifecycle transition writes its outbox pointer")

	require.NoError(t, store.Close())
	store, _, err = Open(ctx, path)
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	persisted, err := store.FeedLifecycle(ctx, "one")
	require.NoError(t, err)
	assert.Equal(t, state, persisted)
}

func TestUnpublishPreservesFalseOPMLPreference(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	require.NoError(t, store.Import(ctx, "config.toml", []ImportedFeed{{ID: "one", Settings: "url = \"https://example.com/one\"\nopml = false"}}, ""))
	state, err := store.ApplyFeedActionWithPreference(ctx, "one", 1, ActionUnpublish, false)
	require.NoError(t, err)
	require.NotNil(t, state.SavedOPML)
	assert.False(t, *state.SavedOPML)
	state, err = store.ApplyFeedActionWithPreference(ctx, "one", state.Revision, ActionRepublish, true)
	require.NoError(t, err)
	require.NotNil(t, state.SavedOPML)
	assert.False(t, *state.SavedOPML)
	assert.False(t, state.OPMLIncluded(true), "a saved false preference stays false on republish")
}

func TestUnpublishedFeedStillAllowsDeletionAfterRetirement(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	require.NoError(t, store.Import(ctx, "config.toml", []ImportedFeed{{ID: "one", Settings: `url = "https://example.com/one"`}}, ""))
	state, err := store.ApplyFeedActionWithPreference(ctx, "one", 1, ActionPause, false)
	require.NoError(t, err)
	state, err = store.ApplyFeedActionWithPreference(ctx, "one", state.Revision, ActionRetire, false)
	require.NoError(t, err)
	state, err = store.ApplyFeedActionWithPreference(ctx, "one", state.Revision, ActionUnpublish, false)
	require.NoError(t, err)
	assert.True(t, state.Retired())
	assert.True(t, state.Paused())
	assert.True(t, state.Unpublished())
	deleting, err := store.MarkFeedDeleting(ctx, "one", state.Revision)
	require.NoError(t, err)
	assert.True(t, deleting.Deleting())
	_, err = store.ApplyFeedAction(ctx, "one", deleting.Revision, ActionRestore)
	assert.ErrorIs(t, err, ErrFeedDeleting)
	require.NoError(t, store.DeleteFeed(ctx, "one"))
}
