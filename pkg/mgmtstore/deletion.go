package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mxpv/podsync/pkg/signal"
)

// ErrFeedDeleting means the feed's permanent deletion has started, so it cannot be restored.
var ErrFeedDeleting = errors.New("feed deletion has started")

// ErrFeedNotDeleting means a feed's records were to be removed before its deletion started.
var ErrFeedNotDeleting = errors.New("feed deletion has not started")

// feedRecordTables are the management tables whose rows belong to one feed, by feed_id, and what
// a deletion plan calls them. Permanent deletion removes these rows with the feed.
var feedRecordTables = []struct{ table, kind string }{
	{"feed_import_records", "import record"},
	{"metadata_overrides", "metadata overrides"},
	{"metadata_review_feeds", "metadata review setting"},
	{"metadata_reviews", "metadata review decisions"},
	{"episode_policies", "episode ledger entries"},
	{"feed_profiles", "audio profile link"},
	{"publication_snapshots", "published RSS revisions"},
	{"execution_history", "update history"},
	{"episode_decision_history", "episode decision history"},
	{"execution_evidence", "execution evidence"},
	{"finished_signature_jobs", "finished signature jobs"},
	{"signal_rules", "signal rules"},
}

// feedHistoryTables keep a deleted feed's rows: the event log and its incidents record what
// happened to the feed, its deletion included, and age out under their own retention.
var feedHistoryTables = []string{"signal_events", "signal_incidents", "signal_cooldowns", "signal_batches"}

// FeedRecordCount is how many rows of one kind a feed has.
type FeedRecordCount struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// FeedSignalRule is a signal rule scoped to one feed.
type FeedSignalRule struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// FeedRecords is what permanent deletion removes from the management store besides the feed row.
type FeedRecords struct {
	// Counts lists each kind of record the feed has, in a fixed order; kinds without rows are left out.
	Counts      []FeedRecordCount `json:"counts"`
	SignalRules []FeedSignalRule  `json:"signal_rules"`
}

// FeedRecords counts the rows permanent deletion of feed id would remove.
func (s *Store) FeedRecords(ctx context.Context, id string) (FeedRecords, error) {
	records := FeedRecords{Counts: []FeedRecordCount{}, SignalRules: []FeedSignalRule{}}
	for _, t := range feedRecordTables {
		var count int
		if err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM `+t.table+` WHERE feed_id = ?`, id).Scan(&count); err != nil {
			return FeedRecords{}, fmt.Errorf("count %s: %w", t.table, err)
		}
		if count > 0 {
			records.Counts = append(records.Counts, FeedRecordCount{Kind: t.kind, Count: count})
		}
	}
	rows, err := s.db().QueryContext(ctx, `SELECT id, name FROM signal_rules WHERE feed_id = ? ORDER BY id`, id)
	if err != nil {
		return FeedRecords{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rule FeedSignalRule
		if err := rows.Scan(&rule.ID, &rule.Name); err != nil {
			return FeedRecords{}, err
		}
		records.SignalRules = append(records.SignalRules, rule)
	}
	return records, rows.Err()
}

// MarkFeedDeleting starts the permanent deletion of a retired feed at the revision its plan saw.
// From then on the feed stays retired and cannot be restored. Marking a feed whose deletion has
// already started returns it unchanged, so a retried deletion continues.
func (s *Store) MarkFeedDeleting(ctx context.Context, id string, expected int64) (FeedLifecycle, error) {
	var state FeedLifecycle
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if state, err = scanLifecycle(tx.QueryRowContext(ctx, `SELECT `+lifecycleColumns+` FROM feeds WHERE id = ?`, id)); err != nil {
			return err
		}
		switch {
		case state.Deleting():
			return nil
		case !state.Retired():
			return ErrFeedNotRetired
		case state.Revision != expected:
			return ErrRevisionConflict
		}
		state.DeletingAt = s.timestamp()
		state.Revision++
		_, err = tx.ExecContext(ctx, `UPDATE feeds SET deleting_at = ?, revision = ?, updated_at = ? WHERE id = ?`,
			state.DeletingAt, state.Revision, state.DeletingAt, id)
		return err
	})
	if err != nil {
		return FeedLifecycle{}, err
	}
	return state, nil
}

// DeleteFeed removes a feed whose deletion has started, every row in feedRecordTables that
// belongs to it, and records the feed_deleted event with its outbox pointer, in one transaction.
// The event is recorded before the feed's own signal rules go, so they can still match it.
func (s *Store) DeleteFeed(ctx context.Context, id string) error {
	event, err := s.newSignal(signal.FeedDeleted, id, "")
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		state, err := scanLifecycle(tx.QueryRowContext(ctx, `SELECT `+lifecycleColumns+` FROM feeds WHERE id = ?`, id))
		if err != nil {
			return err
		}
		if !state.Deleting() {
			return ErrFeedNotDeleting
		}
		if err := recordSignal(ctx, tx, event); err != nil {
			return err
		}
		for _, t := range feedRecordTables {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+t.table+` WHERE feed_id = ?`, id); err != nil {
				return fmt.Errorf("delete %s: %w", t.table, err)
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM feeds WHERE id = ?`, id)
		return err
	}, Event{Kind: "signal.event", Payload: []byte(event.ID)})
}
