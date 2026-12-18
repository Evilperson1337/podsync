package mgmtstore

import (
	"context"
	"errors"
	"time"
)

// ExecutionEvent is one immutable point in a feed run's history.
type ExecutionEvent struct {
	ID          int64
	ExecutionID string
	FeedID      string
	Event       string
	Detail      string
	RecordedAt  time.Time
}

// EpisodeDecision is an immutable account of a choice made for one episode.
type EpisodeDecision struct {
	ID              int64
	ExecutionID     string
	FeedID          string
	EpisodeID       string
	ReasonCode      string
	Reason          string
	Source          string
	FailureCategory string
	RecordedAt      time.Time
}

// ExecutionEvidence is one immutable historical evidence record for a download or hook run.
type ExecutionEvidence struct {
	ID          int64
	ExecutionID string
	FeedID      string
	EpisodeID   string
	Kind        string
	Outcome     string
	Payload     []byte
	RecordedAt  time.Time
}

var ErrInvalidHistory = errors.New("invalid history record")

// AppendExecutionEvent records a start or outcome without changing earlier records.
func (s *Store) AppendExecutionEvent(ctx context.Context, event ExecutionEvent) error {
	if event.ExecutionID == "" || event.FeedID == "" || (event.Event != "started" && event.Event != "succeeded" && event.Event != "failed") {
		return ErrInvalidHistory
	}
	_, err := s.db().ExecContext(ctx, `INSERT INTO execution_history (execution_id, feed_id, event, detail, recorded_at) VALUES (?, ?, ?, ?, ?)`,
		event.ExecutionID, event.FeedID, event.Event, event.Detail, s.now().UTC().UnixNano())
	return err
}

// AppendEpisodeDecision records a decision associated with the run that made it.
func (s *Store) AppendEpisodeDecision(ctx context.Context, decision EpisodeDecision) error {
	if decision.ExecutionID == "" || decision.FeedID == "" || decision.EpisodeID == "" || decision.ReasonCode == "" || decision.Source == "" {
		return ErrInvalidHistory
	}
	_, err := s.db().ExecContext(ctx, `INSERT INTO episode_decision_history (execution_id, feed_id, episode_id, reason_code, reason, source, failure_category, recorded_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		decision.ExecutionID, decision.FeedID, decision.EpisodeID, decision.ReasonCode, decision.Reason, decision.Source, decision.FailureCategory, s.now().UTC().UnixNano())
	return err
}

// AppendExecutionEvidence records one redacted download or hook evidence payload.
func (s *Store) AppendExecutionEvidence(ctx context.Context, evidence ExecutionEvidence) error {
	if evidence.ExecutionID == "" || evidence.FeedID == "" || (evidence.Kind != "download" && evidence.Kind != "hook") ||
		(evidence.Outcome != "succeeded" && evidence.Outcome != "failed") || len(evidence.Payload) == 0 {
		return ErrInvalidHistory
	}
	_, err := s.db().ExecContext(ctx, `INSERT INTO execution_evidence (execution_id, feed_id, episode_id, kind, outcome, payload, recorded_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		evidence.ExecutionID, evidence.FeedID, evidence.EpisodeID, evidence.Kind, evidence.Outcome, string(evidence.Payload), s.now().UTC().UnixNano())
	return err
}

// ExecutionHistory returns events for one execution in append order.
func (s *Store) ExecutionHistory(ctx context.Context, executionID string) ([]ExecutionEvent, error) {
	return s.executionEvents(ctx, `SELECT id, execution_id, feed_id, event, detail, recorded_at FROM execution_history WHERE execution_id = ? ORDER BY id`, executionID)
}

// EpisodeExecutionEvents returns the start and outcome events of every run that recorded a
// decision for one episode, in append order. Runs that never touched the episode are left out.
func (s *Store) EpisodeExecutionEvents(ctx context.Context, feedID, episodeID string) ([]ExecutionEvent, error) {
	return s.executionEvents(ctx, `SELECT id, execution_id, feed_id, event, detail, recorded_at FROM execution_history
		WHERE execution_id IN (SELECT execution_id FROM episode_decision_history WHERE feed_id = ? AND episode_id = ?) ORDER BY id`, feedID, episodeID)
}

func (s *Store) executionEvents(ctx context.Context, query string, args ...any) ([]ExecutionEvent, error) {
	rows, err := s.db().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []ExecutionEvent
	for rows.Next() {
		var event ExecutionEvent
		var stamp int64
		if err := rows.Scan(&event.ID, &event.ExecutionID, &event.FeedID, &event.Event, &event.Detail, &stamp); err != nil {
			return nil, err
		}
		event.RecordedAt = time.Unix(0, stamp).UTC()
		events = append(events, event)
	}
	return events, rows.Err()
}

// EpisodeDecisions returns the retained decisions for one episode, newest first.
func (s *Store) EpisodeDecisions(ctx context.Context, feedID, episodeID string) ([]EpisodeDecision, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, execution_id, feed_id, episode_id, reason_code, reason, source, failure_category, recorded_at FROM episode_decision_history WHERE feed_id = ? AND episode_id = ? ORDER BY id DESC`, feedID, episodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var decisions []EpisodeDecision
	for rows.Next() {
		var decision EpisodeDecision
		var stamp int64
		if err := rows.Scan(&decision.ID, &decision.ExecutionID, &decision.FeedID, &decision.EpisodeID, &decision.ReasonCode, &decision.Reason, &decision.Source, &decision.FailureCategory, &stamp); err != nil {
			return nil, err
		}
		decision.RecordedAt = time.Unix(0, stamp).UTC()
		decisions = append(decisions, decision)
	}
	return decisions, rows.Err()
}

// EpisodeEvidence returns the retained evidence for one episode in append order.
func (s *Store) EpisodeEvidence(ctx context.Context, feedID, episodeID string) ([]ExecutionEvidence, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, execution_id, feed_id, episode_id, kind, outcome, payload, recorded_at FROM execution_evidence WHERE feed_id = ? AND episode_id = ? ORDER BY id`, feedID, episodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []ExecutionEvidence
	for rows.Next() {
		var item ExecutionEvidence
		var payload string
		var stamp int64
		if err := rows.Scan(&item.ID, &item.ExecutionID, &item.FeedID, &item.EpisodeID, &item.Kind, &item.Outcome, &payload, &stamp); err != nil {
			return nil, err
		}
		item.Payload = []byte(payload)
		item.RecordedAt = time.Unix(0, stamp).UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

// ExecutionEvidence returns the evidence recorded for one execution in append order.
func (s *Store) ExecutionEvidence(ctx context.Context, executionID string) ([]ExecutionEvidence, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, execution_id, feed_id, episode_id, kind, outcome, payload, recorded_at FROM execution_evidence WHERE execution_id = ? ORDER BY id`, executionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []ExecutionEvidence
	for rows.Next() {
		var item ExecutionEvidence
		var payload string
		var stamp int64
		if err := rows.Scan(&item.ID, &item.ExecutionID, &item.FeedID, &item.EpisodeID, &item.Kind, &item.Outcome, &payload, &stamp); err != nil {
			return nil, err
		}
		item.Payload = []byte(payload)
		item.RecordedAt = time.Unix(0, stamp).UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

// HistoryRetentionDays returns the management setting, initialized to 90 days.
func (s *Store) HistoryRetentionDays(ctx context.Context) (int, error) {
	var days int
	err := s.db().QueryRowContext(ctx, `SELECT retention_days FROM history_settings WHERE id = 1`).Scan(&days)
	return days, err
}

// SetHistoryRetentionDays changes the management-owned retention setting.
func (s *Store) SetHistoryRetentionDays(ctx context.Context, days int) error {
	if days < 1 {
		return ErrInvalidHistory
	}
	_, err := s.db().ExecContext(ctx, `UPDATE history_settings SET retention_days = ? WHERE id = 1`, days)
	return err
}

// PruneHistory removes records strictly older than the configured retention period.
// Its cutoff is calculated once so all retained history and snapshots share the same boundary.
func (s *Store) PruneHistory(ctx context.Context) error {
	days, err := s.HistoryRetentionDays(ctx)
	if err != nil {
		return err
	}
	cutoff := s.now().UTC().Add(-time.Duration(days) * 24 * time.Hour).UnixNano()
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM execution_history WHERE recorded_at < ?`, cutoff); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM episode_decision_history WHERE recorded_at < ?`, cutoff); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM finished_signature_jobs WHERE finished_at < ?`, cutoff); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM publication_snapshots WHERE created_at < ?`, cutoff); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM engine_history WHERE recorded_at < ?`, cutoff); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM execution_evidence WHERE recorded_at < ?`, cutoff); err != nil {
		return err
	}
	return tx.Commit()
}
