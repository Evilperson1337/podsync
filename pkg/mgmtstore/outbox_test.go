package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeHandler stands in for the other store. outcomes maps an event kind to what Check reports.
type fakeHandler struct {
	outcomes map[string]Outcome
	checkErr error
	applyErr error
	applied  []Event
	onApply  func(Event)
}

func (h *fakeHandler) Check(_ context.Context, event Event) (Outcome, error) {
	if h.checkErr != nil {
		return OutcomeUnknown, h.checkErr
	}
	return h.outcomes[event.Kind], nil
}

func (h *fakeHandler) Apply(_ context.Context, event Event) error {
	if h.onApply != nil {
		h.onApply(event)
	}
	if h.applyErr != nil {
		return h.applyErr
	}
	h.applied = append(h.applied, event)
	return nil
}

func newOutboxStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "management.db")
	s, err := openTest(path)
	require.NoError(t, err)
	_, err = s.db().Exec(`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	require.NoError(t, err)
	return s, path
}

func eventState(t *testing.T, s *Store, id int64) (status string, attempts int, lastError sql.NullString) {
	t.Helper()
	require.NoError(t, s.db().QueryRow(`SELECT status, attempts, last_error FROM outbox WHERE id = ?`, id).Scan(&status, &attempts, &lastError))
	return status, attempts, lastError
}

func TestWriteCommitsChangeAndEventsTogether(t *testing.T) {
	s, _ := newOutboxStore(t)
	defer func() { _ = s.Close() }()
	ctx := context.Background()

	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO settings (key, value) VALUES ('page_size', '50')`)
		return err
	}, Event{Kind: "badger.feed", Payload: []byte(`{"feed":"news"}`)})
	require.NoError(t, err)

	var settings, events int
	require.NoError(t, s.db().QueryRow(`SELECT COUNT(*) FROM settings`).Scan(&settings))
	require.NoError(t, s.db().QueryRow(`SELECT COUNT(*) FROM outbox WHERE status = 'pending'`).Scan(&events))
	assert.Equal(t, 1, settings)
	assert.Equal(t, 1, events)

	// A failed change records neither the change nor its event.
	err = s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES ('quality', 'high')`); err != nil {
			return err
		}
		return errors.New("validation failed")
	}, Event{Kind: "badger.feed"})
	require.Error(t, err)
	require.NoError(t, s.db().QueryRow(`SELECT COUNT(*) FROM settings`).Scan(&settings))
	require.NoError(t, s.db().QueryRow(`SELECT COUNT(*) FROM outbox`).Scan(&events))
	assert.Equal(t, 1, settings)
	assert.Equal(t, 1, events)
}

func TestWriteRejectsEventWithoutKind(t *testing.T) {
	s, _ := newOutboxStore(t)
	defer func() { _ = s.Close() }()
	assert.Error(t, s.Write(context.Background(), nil, Event{}))
}

// A crash after the management write commits, but before the other store is updated, is
// finished by reconciliation on the next start.
func TestReconcileFinishesWriteInterruptedByCrash(t *testing.T) {
	s, path := newOutboxStore(t)
	ctx := context.Background()
	require.NoError(t, s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO settings (key, value) VALUES ('page_size', '50')`)
		return err
	}, Event{Kind: "badger.feed", Payload: []byte("news")}))
	require.NoError(t, s.Close()) // the process stops here, before the Badger write

	s, err := openTest(path)
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	handler := &fakeHandler{outcomes: map[string]Outcome{"badger.feed": OutcomeNotApplied}}
	report, err := s.Reconcile(ctx, handler)
	require.NoError(t, err)
	assert.Equal(t, ReconcileReport{Done: 1}, report)
	require.Len(t, handler.applied, 1)
	assert.Equal(t, []byte("news"), handler.applied[0].Payload)

	// A second run finds nothing to do.
	report, err = s.Reconcile(ctx, handler)
	require.NoError(t, err)
	assert.Equal(t, ReconcileReport{}, report)
	assert.Len(t, handler.applied, 1, "an event is applied once")
}

func TestReconcileDoesNotReapplyAnAppliedEvent(t *testing.T) {
	s, _ := newOutboxStore(t)
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	require.NoError(t, s.Write(ctx, nil, Event{Kind: "badger.feed"}))

	handler := &fakeHandler{outcomes: map[string]Outcome{"badger.feed": OutcomeApplied}}
	report, err := s.Reconcile(ctx, handler)
	require.NoError(t, err)
	assert.Equal(t, ReconcileReport{Done: 1}, report)
	assert.Empty(t, handler.applied, "an effect that already happened is not applied again")
}

func TestReconcileLeavesUnknownOutcomePending(t *testing.T) {
	s, _ := newOutboxStore(t)
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	require.NoError(t, s.Write(ctx, nil, Event{Kind: "badger.feed"}))

	handler := &fakeHandler{outcomes: map[string]Outcome{"badger.feed": OutcomeUnknown}}
	report, err := s.Reconcile(ctx, handler)
	require.NoError(t, err)
	assert.Equal(t, ReconcileReport{Pending: 1}, report)
	assert.Empty(t, handler.applied, "an unknown outcome is never retried blindly")

	status, attempts, lastError := eventState(t, s, 1)
	assert.Equal(t, "pending", status)
	assert.Equal(t, 0, attempts)
	assert.Contains(t, lastError.String, "unknown")
}

func TestReconcileLeavesFailedCheckPending(t *testing.T) {
	s, _ := newOutboxStore(t)
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	require.NoError(t, s.Write(ctx, nil, Event{Kind: "badger.feed"}))

	handler := &fakeHandler{checkErr: errors.New("badger unavailable")}
	report, err := s.Reconcile(ctx, handler)
	require.NoError(t, err)
	assert.Equal(t, ReconcileReport{Pending: 1}, report)
	assert.Empty(t, handler.applied)
	_, _, lastError := eventState(t, s, 1)
	assert.Contains(t, lastError.String, "badger unavailable")
}

// The attempt is recorded before Apply runs, so if Apply crashes, the next run knows an attempt
// was made and checks first.
func TestReconcileRecordsAttemptBeforeApply(t *testing.T) {
	s, _ := newOutboxStore(t)
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	require.NoError(t, s.Write(ctx, nil, Event{Kind: "badger.feed"}))

	attemptsDuringApply := -1
	handler := &fakeHandler{
		outcomes: map[string]Outcome{"badger.feed": OutcomeNotApplied},
		applyErr: errors.New("disk full"),
		onApply: func(Event) {
			_, attemptsDuringApply, _ = eventState(t, s, 1)
		},
	}
	report, err := s.Reconcile(ctx, handler)
	require.NoError(t, err)
	assert.Equal(t, ReconcileReport{Pending: 1}, report)
	assert.Equal(t, 1, attemptsDuringApply, "the attempt is on disk before Apply runs")

	status, attempts, lastError := eventState(t, s, 1)
	assert.Equal(t, "pending", status)
	assert.Equal(t, 1, attempts)
	assert.Contains(t, lastError.String, "disk full")
}
