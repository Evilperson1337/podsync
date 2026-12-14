package mgmtstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/pkg/errors"
)

// ErrCommitUncertain means a failed Commit did not prove whether the write persisted.
var ErrCommitUncertain = errors.New("management write commit outcome uncertain")

// Event is a change another store must make after a management write commits, such as an update
// to Badger. The management write and its events commit together, so neither can happen without
// the other being recorded.
type Event struct {
	ID       int64
	Kind     string
	Payload  []byte
	Attempts int
}

// Outcome is what a Handler knows about whether an event's effect has already happened.
type Outcome int

const (
	// OutcomeNotApplied means the effect is known to be absent, so it is safe to apply.
	OutcomeNotApplied Outcome = iota
	// OutcomeApplied means the effect is already there. The event is marked done without applying.
	OutcomeApplied
	// OutcomeUnknown means the handler cannot tell. The event stays pending and is not retried.
	OutcomeUnknown
)

// Handler applies events to the other store.
type Handler interface {
	// Check reports whether the event's effect has already happened. It is always called before
	// Apply, because an earlier attempt may have succeeded without being recorded.
	Check(ctx context.Context, event Event) (Outcome, error)
	// Apply makes the event's effect.
	Apply(ctx context.Context, event Event) error
}

// ReconcileReport counts what one Reconcile run did.
type ReconcileReport struct {
	Done    int // marked done, whether applied now or found already applied
	Pending int // still pending: unknown outcome, or a check or apply that failed
}

// Write runs fn in a transaction and records events in the same transaction. If fn returns an
// error, nothing is written.
func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error, events ...Event) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin management write")
	}
	if fn != nil {
		if err := fn(tx); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	now := s.timestamp()
	for _, event := range events {
		if event.Kind == "" {
			_ = tx.Rollback()
			return errors.New("outbox event needs a kind")
		}
		payload := event.Payload
		if payload == nil {
			payload = []byte{}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO outbox (kind, payload, status, created_at, updated_at) VALUES (?, ?, 'pending', ?, ?)`,
			event.Kind, payload, now, now); err != nil {
			_ = tx.Rollback()
			return errors.Wrap(err, "record outbox event")
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: %w", ErrCommitUncertain, err)
	}
	return nil
}

// Reconcile works through pending events in the order they were written. For each one it asks
// the handler whether the effect has already happened, and only applies it when the answer is
// OutcomeNotApplied. The attempt is recorded before Apply runs, so a crash during Apply leaves
// evidence that the next run must check. Events with an unknown outcome or a failure stay pending.
func (s *Store) Reconcile(ctx context.Context, handler Handler) (ReconcileReport, error) {
	var report ReconcileReport
	events, err := s.pendingEvents(ctx)
	if err != nil {
		return report, err
	}
	for _, event := range events {
		outcome, err := handler.Check(ctx, event)
		switch {
		case err != nil:
			if err := s.recordFailure(ctx, event.ID, "check: "+err.Error()); err != nil {
				return report, err
			}
			report.Pending++
			continue
		case outcome == OutcomeUnknown:
			if err := s.recordFailure(ctx, event.ID, "outcome unknown; not retried"); err != nil {
				return report, err
			}
			report.Pending++
			continue
		case outcome == OutcomeApplied:
			if err := s.markDone(ctx, event.ID); err != nil {
				return report, err
			}
			report.Done++
			continue
		}

		if err := s.recordAttempt(ctx, event.ID); err != nil {
			return report, err
		}
		event.Attempts++
		if err := handler.Apply(ctx, event); err != nil {
			if err := s.recordFailure(ctx, event.ID, "apply: "+err.Error()); err != nil {
				return report, err
			}
			report.Pending++
			continue
		}
		if err := s.markDone(ctx, event.ID); err != nil {
			return report, err
		}
		report.Done++
	}
	return report, nil
}

func (s *Store) pendingEvents(ctx context.Context) ([]Event, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, kind, payload, attempts FROM outbox WHERE status = 'pending' ORDER BY id`)
	if err != nil {
		return nil, errors.Wrap(err, "list pending outbox events")
	}
	defer func() { _ = rows.Close() }()
	var events []Event
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.Kind, &event.Payload, &event.Attempts); err != nil {
			return nil, errors.Wrap(err, "read outbox event")
		}
		events = append(events, event)
	}
	return events, errors.Wrap(rows.Err(), "list pending outbox events")
}

func (s *Store) recordAttempt(ctx context.Context, id int64) error {
	_, err := s.db().ExecContext(ctx, `UPDATE outbox SET attempts = attempts + 1, updated_at = ? WHERE id = ?`, s.timestamp(), id)
	return errors.Wrapf(err, "record attempt for outbox event %d", id)
}

func (s *Store) recordFailure(ctx context.Context, id int64, reason string) error {
	_, err := s.db().ExecContext(ctx, `UPDATE outbox SET last_error = ?, updated_at = ? WHERE id = ?`, reason, s.timestamp(), id)
	return errors.Wrapf(err, "record failure for outbox event %d", id)
}

func (s *Store) markDone(ctx context.Context, id int64) error {
	_, err := s.db().ExecContext(ctx, `UPDATE outbox SET status = 'done', last_error = NULL, updated_at = ? WHERE id = ?`, s.timestamp(), id)
	return errors.Wrapf(err, "mark outbox event %d done", id)
}

func (s *Store) timestamp() string {
	return s.now().UTC().Format(time.RFC3339Nano)
}
