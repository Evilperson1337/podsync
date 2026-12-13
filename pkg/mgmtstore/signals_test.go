package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mxpv/podsync/pkg/signal"
	"github.com/stretchr/testify/require"
)

func TestSignalEmissionMatchesFeedAndCommitsOutbox(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	own, err := store.SaveSignalRule(ctx, signal.Rule{Name: "one", Types: []signal.Type{signal.UpdateFailed, signal.StorageNearlyFull}, FeedID: "one", MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "critical", Types: []signal.Type{signal.StorageNearlyFull}, MinSeverity: signal.Critical, Enabled: true})
	require.NoError(t, err)
	other, err := store.EmitSignal(ctx, signal.UpdateFailed, "other")
	require.NoError(t, err)
	matches, err := store.MatchedSignalRules(ctx, other.ID)
	require.NoError(t, err)
	require.Empty(t, matches)
	mine, err := store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	matches, err = store.MatchedSignalRules(ctx, mine.ID)
	require.NoError(t, err)
	require.Equal(t, []signal.Rule{own}, matches)
	global, err := store.EmitSignal(ctx, signal.StorageNearlyFull, "")
	require.NoError(t, err)
	matches, err = store.MatchedSignalRules(ctx, global.ID)
	require.NoError(t, err)
	require.Len(t, matches, 1)
	require.NotEqual(t, own.ID, matches[0].ID)
	// The event ID in each outbox payload references a durable event row.
	rows, err := store.db().QueryContext(ctx, `SELECT payload FROM outbox WHERE kind = 'signal.event' ORDER BY id`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	require.Equal(t, []string{other.ID, mine.ID, global.ID}, ids)
	_, err = store.SaveSignalRule(ctx, signal.Rule{ID: own.ID, Name: "changed", Types: []signal.Type{signal.UpdateSucceeded}, MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	matches, err = store.MatchedSignalRules(ctx, mine.ID)
	require.NoError(t, err)
	require.Equal(t, own, matches[0])
	require.NoError(t, store.DeleteSignalRule(ctx, own.ID))
	matches, err = store.MatchedSignalRules(ctx, mine.ID)
	require.NoError(t, err)
	require.Equal(t, own, matches[0])
}

func TestSignalOutboxFailureRollsBackHistory(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.db().ExecContext(ctx, `CREATE TRIGGER refuse_signal_outbox BEFORE INSERT ON outbox WHEN NEW.kind = 'signal.event' BEGIN SELECT RAISE(FAIL, 'refused'); END`)
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.Error(t, err)
	var events, pointers int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_events`).Scan(&events))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE kind = 'signal.event'`).Scan(&pointers))
	require.Zero(t, events)
	require.Zero(t, pointers)
}

func TestSignalListUsesInsertionOrderAcrossOldTimestampFormats(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	for _, row := range [][2]string{{"old", "2026-01-01T12:00:00Z"}, {"new", "2026-01-01T12:00:00.000000001Z"}} {
		_, err := store.db().ExecContext(ctx, `INSERT INTO signal_events (id, type, severity, feed_id, occurred_at) VALUES (?, 'update_failed', 'warning', 'feed', ?)`, row[0], row[1])
		require.NoError(t, err)
	}
	events, err := store.ListSignals(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, "new", events[0].ID)
	require.Equal(t, "old", events[1].ID)
}
