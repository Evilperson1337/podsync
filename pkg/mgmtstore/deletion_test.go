package mgmtstore

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/signal"
)

// A table added later with a feed_id column must be classified: deleted with the feed, or kept
// as history. Otherwise permanent deletion would leave its rows behind unnoticed.
func TestEveryFeedTableIsClassified(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	classified := map[string]bool{}
	for _, t := range feedRecordTables {
		classified[t.table] = true
	}
	for _, table := range feedHistoryTables {
		classified[table] = true
	}
	rows, err := store.db().QueryContext(ctx, `SELECT m.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type = 'table' AND c.name = 'feed_id' ORDER BY m.name`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	found := 0
	for rows.Next() {
		var table string
		require.NoError(t, rows.Scan(&table))
		require.True(t, classified[table], "table %s has a feed_id column: add it to feedRecordTables or feedHistoryTables", table)
		found++
	}
	require.NoError(t, rows.Err())
	require.Equal(t, len(classified), found, "every classified table exists")
}

// seedFeedRows gives feed id one row in every table permanent deletion clears.
func seedFeedRows(t *testing.T, store *Store, id string) {
	t.Helper()
	ctx := context.Background()
	statements := []string{
		`INSERT INTO metadata_overrides (feed_id, episode_id, field, value, source, set_at) VALUES (?, 'e1', 'title', 'T', 'admin', '2026-01-01')`,
		`INSERT INTO metadata_review_feeds (feed_id, enabled) VALUES (?, 1)`,
		`INSERT INTO metadata_reviews (feed_id, episode_id, field, source_value, candidate_value, proposed_at) VALUES (?, 'e1', 'title', 'a', 'b', '2026-01-01')`,
		`INSERT INTO episode_policies (feed_id, episode_id, protected, updated_at) VALUES (?, 'e1', 1, '2026-01-01')`,
		`INSERT INTO feed_profiles (feed_id, profile_id, profile_revision, copied_at) VALUES (?, (SELECT id FROM audio_profiles WHERE name = 'voice'), 1, '2026-01-01')`,
		`INSERT INTO publication_snapshots (feed_id, kind, content, sha256, created_at) VALUES (?, 'rss', '<rss/>', 'x', 1)`,
		`INSERT INTO execution_history (execution_id, feed_id, event, recorded_at) VALUES ('x', ?, 'started', 1)`,
		`INSERT INTO episode_decision_history (execution_id, feed_id, episode_id, reason_code, reason, source, recorded_at) VALUES ('x', ?, 'e1', 'r', 'r', 's', 1)`,
		`INSERT INTO execution_evidence (execution_id, feed_id, episode_id, kind, outcome, payload, recorded_at) VALUES ('x', ?, 'e1', 'download', 'failed', '{}', 1)`,
		`INSERT INTO finished_signature_jobs (id, feed_id, finished_at, payload) VALUES ('job-' || ?1, ?1, 1, '{}')`,
		`INSERT INTO signal_rules (name, types, feed_id, min_severity, enabled) VALUES ('rule for ' || ?1, '["feed_deleted"]', ?1, 'info', 1)`,
	}
	for _, statement := range statements {
		_, err := store.db().ExecContext(ctx, statement, id)
		require.NoError(t, err, statement)
	}
}

// feedRows renders every row of feed id in the feed tables, to compare a neighbour before and after.
func feedRows(t *testing.T, store *Store, id string) string {
	t.Helper()
	var out strings.Builder
	tables := make([]string, 0, 1+len(feedRecordTables))
	tables = append(tables, "feeds")
	for _, t := range feedRecordTables {
		tables = append(tables, t.table)
	}
	for _, table := range append(tables, feedHistoryTables...) {
		column := "feed_id"
		if table == "feeds" {
			column = "id"
		}
		rows, err := store.db().QueryContext(context.Background(), `SELECT * FROM `+table+` WHERE `+column+` = ? ORDER BY 1`, id)
		require.NoError(t, err)
		columns, err := rows.Columns()
		require.NoError(t, err)
		for rows.Next() {
			values := make([]sql.NullString, len(columns))
			pointers := make([]any, len(values))
			for i := range values {
				pointers[i] = &values[i]
			}
			require.NoError(t, rows.Scan(pointers...))
			fmt.Fprintf(&out, "%s %v\n", table, values)
		}
		require.NoError(t, rows.Close())
	}
	return out.String()
}

func TestFeedDeletionRemovesOnlyThatRetiredFeed(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	require.NoError(t, store.Import(ctx, "config.toml", []ImportedFeed{
		{ID: "one", Settings: `url = "https://example.com/one"`},
		{ID: "two", Settings: `url = "https://example.com/two"`},
	}, ""))
	_, err = store.db().ExecContext(ctx, `INSERT INTO audio_profiles (name, settings, updated_at) VALUES ('voice', '', '2026-01-01')`)
	require.NoError(t, err)
	seedFeedRows(t, store, "one")
	seedFeedRows(t, store, "two")
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "two")
	require.NoError(t, err)

	records, err := store.FeedRecords(ctx, "one")
	require.NoError(t, err)
	require.Len(t, records.Counts, len(feedRecordTables), "the plan names every kind of record the feed has")
	require.Equal(t, []FeedSignalRule{{ID: 1, Name: "rule for one"}}, records.SignalRules)

	_, err = store.MarkFeedDeleting(ctx, "one", 1)
	require.ErrorIs(t, err, ErrFeedNotRetired, "an active feed cannot be deleted")
	require.ErrorIs(t, store.DeleteFeed(ctx, "one"), ErrFeedNotDeleting)
	retired, err := store.SetFeedRetired(ctx, "one", 1, true)
	require.NoError(t, err)
	_, err = store.MarkFeedDeleting(ctx, "one", retired.Revision-1)
	require.ErrorIs(t, err, ErrRevisionConflict, "a stale plan cannot start the deletion")
	_, err = store.MarkFeedDeleting(ctx, "missing", 1)
	require.ErrorIs(t, err, sql.ErrNoRows)

	neighbour := feedRows(t, store, "two")
	deleting, err := store.MarkFeedDeleting(ctx, "one", retired.Revision)
	require.NoError(t, err)
	require.True(t, deleting.Deleting())
	require.True(t, deleting.Retired(), "the feed stays retired while it is deleted")
	_, err = store.SetFeedRetired(ctx, "one", deleting.Revision, false)
	require.ErrorIs(t, err, ErrFeedDeleting, "a feed whose deletion started cannot be restored")
	again, err := store.MarkFeedDeleting(ctx, "one", retired.Revision)
	require.NoError(t, err, "a retried deletion continues")
	require.Equal(t, deleting, again)

	require.NoError(t, store.DeleteFeed(ctx, "one"))
	_, err = store.FeedLifecycle(ctx, "one")
	require.ErrorIs(t, err, sql.ErrNoRows)
	records, err = store.FeedRecords(ctx, "one")
	require.NoError(t, err)
	require.Empty(t, records.Counts)
	require.Empty(t, records.SignalRules)
	require.Equal(t, neighbour, feedRows(t, store, "two"), "the neighbouring feed's rows are untouched")

	events, err := store.ListSignals(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, signal.FeedDeleted, events[0].Type)
	require.Equal(t, "one", events[0].FeedID)
	require.Len(t, events, 4, "earlier events of the deleted feed stay in the history")
	var pointers, matches int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE kind = 'signal.event' AND CAST(payload AS TEXT) = ?`, events[0].ID).Scan(&pointers))
	require.Equal(t, 1, pointers, "the event is delivered through the outbox")
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_matches WHERE event_id = ?`, events[0].ID).Scan(&matches))
	require.Equal(t, 1, matches, "the feed's own rule still matched its deletion")

	require.ErrorIs(t, store.DeleteFeed(ctx, "one"), sql.ErrNoRows)
}

func TestFeedDeletionRollsBackWhenTheEventCannotBeWritten(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	require.NoError(t, store.Import(ctx, "config.toml", []ImportedFeed{{ID: "one", Settings: `url = "https://example.com/one"`}}, ""))
	retired, err := store.SetFeedRetired(ctx, "one", 1, true)
	require.NoError(t, err)
	_, err = store.MarkFeedDeleting(ctx, "one", retired.Revision)
	require.NoError(t, err)
	_, err = store.db().ExecContext(ctx, `CREATE TRIGGER refuse_outbox BEFORE INSERT ON outbox BEGIN SELECT RAISE(FAIL, 'refused'); END`)
	require.NoError(t, err)
	require.Error(t, store.DeleteFeed(ctx, "one"))
	state, err := store.FeedLifecycle(ctx, "one")
	require.NoError(t, err, "the feed row stays when the event is not recorded")
	require.True(t, state.Deleting())
}

// deleteFeed permanently deletes feed id the only way a feed leaves the store: retired, marked
// deleting, then deleted.
func deleteFeed(t *testing.T, store *Store, id string) {
	t.Helper()
	ctx := context.Background()
	state, err := store.FeedLifecycle(ctx, id)
	require.NoError(t, err)
	state, err = store.SetFeedRetired(ctx, id, state.Revision, true)
	require.NoError(t, err)
	_, err = store.MarkFeedDeleting(ctx, id, state.Revision)
	require.NoError(t, err)
	require.NoError(t, store.DeleteFeed(ctx, id))
}
