package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mxpv/podsync/pkg/signal"
)

// recordIncident keeps incident membership in the event's transaction. A
// successful update resolves every open failure incident for its feed, even if
// an earlier incident is outside the current grouping window.
func recordIncident(ctx context.Context, tx *sql.Tx, event signal.Event) (int64, bool, error) {
	if event.Type == signal.UpdateSucceeded {
		_, err := tx.ExecContext(ctx, `UPDATE signal_incidents SET closed_at = ?, close_reason = 'success'
			WHERE feed_id = ? AND type = ? AND closed_at = ''`, event.OccurredAt, event.FeedID, signal.UpdateFailed)
		return 0, true, err
	}
	if !signal.OpensIncident(event.Type) {
		return 0, true, nil
	}
	var windowSeconds int
	if err := tx.QueryRowContext(ctx, `SELECT window_seconds FROM incident_settings WHERE id = 1`).Scan(&windowSeconds); err != nil {
		return 0, false, err
	}
	var id int64
	var lastAt, alertedEventID, closedAt string
	err := tx.QueryRowContext(ctx, `SELECT id, last_at, alerted_event_id, closed_at FROM signal_incidents
		WHERE feed_id = ? AND type = ? ORDER BY id DESC LIMIT 1`, event.FeedID, event.Type).Scan(&id, &lastAt, &alertedEventID, &closedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	newIncident := true
	if err == nil && closedAt == "" {
		last, parseErr := time.Parse(time.RFC3339Nano, lastAt)
		if parseErr != nil {
			return 0, false, fmt.Errorf("read incident time: %w", parseErr)
		}
		current, parseErr := time.Parse(time.RFC3339Nano, event.OccurredAt)
		if parseErr != nil {
			return 0, false, fmt.Errorf("read event time: %w", parseErr)
		}
		gap := current.Sub(last)
		if gap >= -time.Duration(windowSeconds)*time.Second && gap <= time.Duration(windowSeconds)*time.Second {
			latest := lastAt
			if gap > 0 {
				latest = event.OccurredAt
			}
			if _, err := tx.ExecContext(ctx, `UPDATE signal_incidents SET last_at = ?, event_count = event_count + 1 WHERE id = ?`, latest, id); err != nil {
				return 0, false, err
			}
			newIncident = false
		} else {
			id = 0
		}
	} else {
		id = 0
	}
	if id == 0 {
		result, err := tx.ExecContext(ctx, `INSERT INTO signal_incidents (feed_id, type, severity, opened_at, last_at, event_count)
			VALUES (?, ?, ?, ?, ?, 1)`, event.FeedID, event.Type, event.Severity, event.OccurredAt, event.OccurredAt)
		if err != nil {
			return 0, false, err
		}
		id, err = result.LastInsertId()
		if err != nil {
			return 0, false, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO signal_incident_events (incident_id, event_id) VALUES (?, ?)`, id, event.ID)
	return id, newIncident || alertedEventID == "", err
}

func (s *Store) IncidentWindowSeconds(ctx context.Context) (int, error) {
	var seconds int
	err := s.db().QueryRowContext(ctx, `SELECT window_seconds FROM incident_settings WHERE id = 1`).Scan(&seconds)
	return seconds, err
}

func (s *Store) SetIncidentWindowSeconds(ctx context.Context, seconds int) error {
	if seconds < 1 || seconds > 604800 {
		return errors.New("incident window must be from 1 second to 7 days")
	}
	_, err := s.db().ExecContext(ctx, `UPDATE incident_settings SET window_seconds = ? WHERE id = 1`, seconds)
	return err
}

func (s *Store) ListIncidents(ctx context.Context, limit int) ([]signal.Incident, error) {
	incidents, _, err := s.ListIncidentPage(ctx, limit, 0, false)
	return incidents, err
}

// ListIncidentPage keeps open incidents ahead of closed history. beforeID and
// beforeClosed identify the last row of the previous page.
func (s *Store) ListIncidentPage(ctx context.Context, limit int, beforeID int64, beforeClosed bool) ([]signal.Incident, bool, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	if beforeID < 0 {
		return nil, false, errors.New("incident cursor must be positive")
	}
	query := `SELECT id, feed_id, type, severity, opened_at, last_at, event_count, closed_at, close_reason
		FROM signal_incidents`
	args := make([]any, 0, 2)
	if beforeID > 0 {
		if beforeClosed {
			query += ` WHERE closed_at <> '' AND id < ?`
			args = append(args, beforeID)
		} else {
			query += ` WHERE (closed_at = '' AND id < ?) OR closed_at <> ''`
			args = append(args, beforeID)
		}
	}
	query += ` ORDER BY CASE WHEN closed_at = '' THEN 0 ELSE 1 END, id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.db().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]signal.Incident, 0)
	for rows.Next() {
		var incident signal.Incident
		if err := rows.Scan(&incident.ID, &incident.FeedID, &incident.Type, &incident.Severity,
			&incident.OpenedAt, &incident.LastAt, &incident.EventCount, &incident.ClosedAt, &incident.CloseReason); err != nil {
			return nil, false, err
		}
		result = append(result, incident)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(result) > limit
	if more {
		result = result[:limit]
	}
	return result, more, nil
}

// CloseIncident is idempotent. Once closed, a later event starts a new incident.
func (s *Store) CloseIncident(ctx context.Context, id int64) (signal.Incident, error) {
	if id <= 0 {
		return signal.Incident{}, sql.ErrNoRows
	}
	_, err := s.db().ExecContext(ctx, `UPDATE signal_incidents SET closed_at = ?, close_reason = 'manual'
		WHERE id = ? AND closed_at = ''`, webhookTime(s.now()), id)
	if err != nil {
		return signal.Incident{}, err
	}
	var incident signal.Incident
	err = s.db().QueryRowContext(ctx, `SELECT id, feed_id, type, severity, opened_at, last_at, event_count, closed_at, close_reason
		FROM signal_incidents WHERE id = ?`, id).Scan(&incident.ID, &incident.FeedID, &incident.Type, &incident.Severity,
		&incident.OpenedAt, &incident.LastAt, &incident.EventCount, &incident.ClosedAt, &incident.CloseReason)
	return incident, err
}
