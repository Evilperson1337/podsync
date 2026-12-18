package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mxpv/podsync/pkg/signal"
)

var ErrFeedAlreadyRetired = errors.New("feed is already retired")
var ErrFeedNotRetired = errors.New("feed is not retired")

// FeedLifecycle is the durable update state of one feed. A retired feed stays in
// the store and keeps its published files, but no new update may be queued. A
// deleting feed is a retired feed whose permanent deletion has started: it cannot
// be restored, and running the deletion again finishes it.
type FeedLifecycle struct {
	ID         string `json:"id"`
	Revision   int64  `json:"revision"`
	RetiredAt  string `json:"retired_at,omitempty"`
	DeletingAt string `json:"deleting_at,omitempty"`
}

func (f FeedLifecycle) Retired() bool  { return f.RetiredAt != "" }
func (f FeedLifecycle) Deleting() bool { return f.DeletingAt != "" }

const lifecycleColumns = `id, revision, retired_at, deleting_at`

type rowScanner interface{ Scan(...any) error }

func scanLifecycle(row rowScanner) (FeedLifecycle, error) {
	var state FeedLifecycle
	err := row.Scan(&state.ID, &state.Revision, &state.RetiredAt, &state.DeletingAt)
	return state, err
}

func (s *Store) FeedLifecycle(ctx context.Context, id string) (FeedLifecycle, error) {
	return scanLifecycle(s.db().QueryRowContext(ctx, `SELECT `+lifecycleColumns+` FROM feeds WHERE id = ?`, id))
}

func (s *Store) FeedLifecycles(ctx context.Context) ([]FeedLifecycle, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT `+lifecycleColumns+` FROM feeds ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]FeedLifecycle, 0)
	for rows.Next() {
		item, err := scanLifecycle(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) RetiredFeedIDs(ctx context.Context) (map[string]bool, error) {
	states, err := s.FeedLifecycles(ctx)
	if err != nil {
		return nil, err
	}
	retired := make(map[string]bool)
	for _, state := range states {
		if state.Retired() {
			retired[state.ID] = true
		}
	}
	return retired, nil
}

// SetFeedRetired commits the lifecycle change, signal history and outbox pointer
// together. The expected feed revision prevents a stale confirmation from acting.
func (s *Store) SetFeedRetired(ctx context.Context, id string, expected int64, retire bool) (FeedLifecycle, error) {
	kind := signal.FeedRetired
	if !retire {
		kind = signal.FeedRestored
	}
	event, err := s.newSignal(kind, id, "")
	if err != nil {
		return FeedLifecycle{}, err
	}
	var state FeedLifecycle
	err = s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if state, err = scanLifecycle(tx.QueryRowContext(ctx, `SELECT `+lifecycleColumns+` FROM feeds WHERE id = ?`, id)); err != nil {
			return err
		}
		if state.Revision != expected {
			return ErrRevisionConflict
		}
		if !retire && state.Deleting() {
			return ErrFeedDeleting
		}
		if retire && state.Retired() {
			return ErrFeedAlreadyRetired
		}
		if !retire && !state.Retired() {
			return ErrFeedNotRetired
		}
		retiredAt := ""
		if retire {
			retiredAt = event.OccurredAt
		}
		result, err := tx.ExecContext(ctx, `UPDATE feeds SET retired_at = ?, revision = revision + 1, updated_at = ? WHERE id = ? AND revision = ?`, retiredAt, event.OccurredAt, id, expected)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return fmt.Errorf("feed retirement changed no rows: %w", ErrRevisionConflict)
		}
		state.Revision++
		state.RetiredAt = retiredAt
		return recordSignal(ctx, tx, event)
	}, Event{Kind: "signal.event", Payload: []byte(event.ID)})
	if err != nil {
		return FeedLifecycle{}, err
	}
	return state, nil
}
