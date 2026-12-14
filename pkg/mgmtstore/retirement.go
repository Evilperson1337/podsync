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
// the store and keeps its published files, but no new update may be queued.
type FeedLifecycle struct {
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
	RetiredAt string `json:"retired_at,omitempty"`
}

func (f FeedLifecycle) Retired() bool { return f.RetiredAt != "" }

func (s *Store) FeedLifecycle(ctx context.Context, id string) (FeedLifecycle, error) {
	var state FeedLifecycle
	err := s.db().QueryRowContext(ctx, `SELECT id, revision, retired_at FROM feeds WHERE id = ?`, id).
		Scan(&state.ID, &state.Revision, &state.RetiredAt)
	return state, err
}

func (s *Store) FeedLifecycles(ctx context.Context) ([]FeedLifecycle, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, revision, retired_at FROM feeds ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]FeedLifecycle, 0)
	for rows.Next() {
		var item FeedLifecycle
		if err := rows.Scan(&item.ID, &item.Revision, &item.RetiredAt); err != nil {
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
	event, err := s.newSignal(kind, id)
	if err != nil {
		return FeedLifecycle{}, err
	}
	var state FeedLifecycle
	err = s.Write(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT id, revision, retired_at FROM feeds WHERE id = ?`, id).
			Scan(&state.ID, &state.Revision, &state.RetiredAt); err != nil {
			return err
		}
		if state.Revision != expected {
			return ErrRevisionConflict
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
