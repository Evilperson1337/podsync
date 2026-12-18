package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mxpv/podsync/pkg/signal"
)

type WebhookDestination struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	URLRef  string `json:"url_ref"`
	Enabled bool   `json:"enabled"`
}

func (d WebhookDestination) Validate() error {
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > 120 {
		return errors.New("destination name is required and must be at most 120 characters")
	}
	validEnv := strings.HasPrefix(d.URLRef, "env:") && len(d.URLRef) > 4
	validFile := strings.HasPrefix(d.URLRef, "file:") && len(d.URLRef) > 5
	if !validEnv && !validFile {
		return errors.New("webhook URL must use an env:NAME or file:PATH reference")
	}
	return nil
}

func (s *Store) ListWebhookDestinations(ctx context.Context) ([]WebhookDestination, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, name, url_ref, enabled FROM webhook_destinations ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]WebhookDestination, 0)
	for rows.Next() {
		var d WebhookDestination
		if err := rows.Scan(&d.ID, &d.Name, &d.URLRef, &d.Enabled); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

func (s *Store) SaveWebhookDestination(ctx context.Context, d WebhookDestination) (WebhookDestination, error) {
	if err := d.Validate(); err != nil {
		return WebhookDestination{}, err
	}
	if d.ID == 0 {
		result, err := s.db().ExecContext(ctx, `INSERT INTO webhook_destinations (name, url_ref, enabled) VALUES (?, ?, ?)`, d.Name, d.URLRef, d.Enabled)
		if err != nil {
			return WebhookDestination{}, err
		}
		d.ID, err = result.LastInsertId()
		return d, err
	}
	result, err := s.db().ExecContext(ctx, `UPDATE webhook_destinations SET name = ?, url_ref = ?, enabled = ? WHERE id = ?`, d.Name, d.URLRef, d.Enabled, d.ID)
	if err != nil {
		return WebhookDestination{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return WebhookDestination{}, err
	}
	if count == 0 {
		return WebhookDestination{}, sql.ErrNoRows
	}
	return d, nil
}

func (s *Store) DeleteWebhookDestination(ctx context.Context, id int64) error {
	_, err := s.db().ExecContext(ctx, `DELETE FROM webhook_destinations WHERE id = ?`, id)
	return err
}

func (s *Store) WebhookMaxAttempts(ctx context.Context) (int, error) {
	var count int
	err := s.db().QueryRowContext(ctx, `SELECT max_attempts FROM webhook_settings WHERE id = 1`).Scan(&count)
	return count, err
}

func (s *Store) SetWebhookMaxAttempts(ctx context.Context, count int) error {
	if count < 1 || count > 32 {
		return errors.New("webhook attempts must be between 1 and 32")
	}
	_, err := s.db().ExecContext(ctx, `UPDATE webhook_settings SET max_attempts = ? WHERE id = 1`, count)
	return err
}

type WebhookDelivery struct {
	ID             int64        `json:"id"`
	Event          signal.Event `json:"event"`
	DestinationID  int64        `json:"destination_id"`
	URLRef         string       `json:"-"`
	Status         string       `json:"status"`
	Attempts       int          `json:"attempts"`
	NextAt         string       `json:"next_at"`
	LastErrorCode  string       `json:"last_error_code,omitempty"`
	BatchID        int64        `json:"batch_id,omitempty"`
	DeliveryPolicy string       `json:"delivery_policy,omitempty"`
	EventCount     int          `json:"event_count,omitempty"`
}

type WebhookAttempt struct {
	ID         int64  `json:"id"`
	DeliveryID int64  `json:"delivery_id"`
	Number     int    `json:"number"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
	ErrorCode  string `json:"error_code,omitempty"`
}

// Fixed-width UTC timestamps sort correctly in SQLite TEXT columns, including at subsecond
// boundaries. RFC3339Nano's variable-width fraction would put a whole second after its fraction.
func webhookTime(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000000000Z") }

// PrepareWebhookDeliveries consumes outbox pointers transactionally. The target references were
// frozen when the event was emitted, so a later destination edit cannot redirect an old event.
func (s *Store) PrepareWebhookDeliveries(ctx context.Context) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT id, payload, created_at FROM outbox WHERE kind = 'signal.event' AND status = 'pending' ORDER BY id`)
	if err != nil {
		return err
	}
	type pointer struct {
		id                 int64
		eventID, createdAt string
	}
	var pointers []pointer
	for rows.Next() {
		var p pointer
		if err := rows.Scan(&p.id, &p.eventID, &p.createdAt); err != nil {
			_ = rows.Close()
			return err
		}
		pointers = append(pointers, p)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, p := range pointers {
		created, err := time.Parse(time.RFC3339Nano, p.createdAt)
		if err != nil {
			return err
		}
		createdAt := webhookTime(created)
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO signal_deliveries
			(event_id, destination_id, url_ref, status, batch_id, next_at, created_at, updated_at)
			SELECT event_id, destination_id, url_ref, 'pending', 0,
				CASE WHEN deliver_at <> '' AND deliver_at > ? THEN deliver_at ELSE ? END, ?, ?
			FROM signal_event_targets WHERE event_id = ?`, createdAt, createdAt, createdAt, createdAt, p.eventID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE outbox SET status = 'done', updated_at = ? WHERE id = ?`, webhookTime(s.now()), p.id); err != nil {
			return err
		}
	}
	settings, err := readSignalSettings(ctx, tx)
	if err != nil {
		return err
	}
	if err := finalizeSignalBatches(ctx, tx, s.now(), settings); err != nil {
		return err
	}
	return tx.Commit()
}

// ClaimDueWebhook records an attempt before the network call. A restarted worker can claim an
// expired lease and retry an uncertain outcome with the same event ID.
func (s *Store) ClaimDueWebhook(ctx context.Context) (WebhookDelivery, WebhookAttempt, bool, error) {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	now := webhookTime(s.now())
	if _, err := tx.ExecContext(ctx, `UPDATE signal_deliveries SET status = 'exhausted', last_error_code = 'destination_disabled', updated_at = ?
		WHERE status = 'pending' AND NOT EXISTS (SELECT 1 FROM webhook_destinations w WHERE w.id = signal_deliveries.destination_id AND w.enabled = 1)`, now); err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	var d WebhookDelivery
	err = tx.QueryRowContext(ctx, `SELECT d.id, e.id, e.type, e.severity, e.feed_id, e.occurred_at, e.reason,
		d.destination_id, d.url_ref, d.status, d.attempts, d.next_at, d.last_error_code, d.batch_id
		FROM signal_deliveries d JOIN signal_events e ON e.id = d.event_id
		WHERE d.status = 'pending' AND d.next_at <= ? ORDER BY d.next_at, d.id LIMIT 1`, now).
		Scan(&d.ID, &d.Event.ID, &d.Event.Type, &d.Event.Severity, &d.Event.FeedID, &d.Event.OccurredAt, &d.Event.Reason,
			&d.DestinationID, &d.URLRef, &d.Status, &d.Attempts, &d.NextAt, &d.LastErrorCode, &d.BatchID)
	if errors.Is(err, sql.ErrNoRows) {
		return WebhookDelivery{}, WebhookAttempt{}, false, tx.Commit()
	}
	if err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	if err := loadBatchPayload(ctx, tx, &d); err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	var maxAttempts int
	if err := tx.QueryRowContext(ctx, `SELECT max_attempts FROM webhook_settings WHERE id = 1`).Scan(&maxAttempts); err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	if d.Attempts >= maxAttempts {
		if _, err := tx.ExecContext(ctx, `UPDATE signal_deliveries SET status = 'exhausted', last_error_code = 'outcome_unknown', updated_at = ? WHERE id = ?`, now, d.ID); err != nil {
			return WebhookDelivery{}, WebhookAttempt{}, false, err
		}
		return WebhookDelivery{}, WebhookAttempt{}, false, tx.Commit()
	}
	if d.Attempts > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE signal_delivery_attempts SET finished_at = ?, error_code = 'outcome_unknown' WHERE delivery_id = ? AND number = ? AND finished_at = ''`, now, d.ID, d.Attempts); err != nil {
			return WebhookDelivery{}, WebhookAttempt{}, false, err
		}
	}
	lease := webhookTime(s.now().Add(time.Minute))
	d.Attempts++
	if _, err := tx.ExecContext(ctx, `UPDATE signal_deliveries SET attempts = ?, next_at = ?, updated_at = ? WHERE id = ?`, d.Attempts, lease, now, d.ID); err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO signal_delivery_attempts (delivery_id, number, started_at) VALUES (?, ?, ?)`, d.ID, d.Attempts, now)
	if err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	attemptID, err := result.LastInsertId()
	if err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return WebhookDelivery{}, WebhookAttempt{}, false, err
	}
	return d, WebhookAttempt{ID: attemptID, DeliveryID: d.ID, Number: d.Attempts, StartedAt: now}, true, nil
}

func (s *Store) FinishWebhookAttempt(ctx context.Context, attempt WebhookAttempt, success bool, status int, code string) error {
	if success {
		code = ""
	}
	if code != "" && code != "destination_denied" && code != "network_error" && code != "http_error" && code != "invalid_reference" {
		return fmt.Errorf("unknown webhook error code %q", code)
	}
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := webhookTime(s.now())
	result, err := tx.ExecContext(ctx, `UPDATE signal_delivery_attempts SET finished_at = ?, http_status = ?, error_code = ? WHERE id = ? AND finished_at = ''`, now, status, code, attempt.ID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return sql.ErrNoRows
	}
	var maxAttempts int
	if err := tx.QueryRowContext(ctx, `SELECT max_attempts FROM webhook_settings WHERE id = 1`).Scan(&maxAttempts); err != nil {
		return err
	}
	state, next := "delivered", now
	if !success {
		state = "pending"
		if attempt.Number >= maxAttempts {
			state = "exhausted"
		} else {
			shift := attempt.Number - 1
			if shift > 10 {
				shift = 10
			}
			next = webhookTime(s.now().Add(time.Minute * time.Duration(1<<shift)))
		}
	}
	updated, err := tx.ExecContext(ctx, `UPDATE signal_deliveries SET status = ?, next_at = ?, last_error_code = ?, updated_at = ? WHERE id = ? AND attempts = ? AND status = 'pending'`, state, next, code, now, attempt.DeliveryID, attempt.Number)
	if err != nil {
		return err
	}
	count, err = updated.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (s *Store) ListWebhookDeliveries(ctx context.Context, limit int) ([]WebhookDelivery, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := s.db().QueryContext(ctx, `SELECT d.id, e.id, e.type, e.severity, e.feed_id, e.occurred_at, e.reason, d.destination_id,
		d.status, d.attempts, d.next_at, d.last_error_code, d.batch_id,
		COALESCE((SELECT policy FROM signal_batches b WHERE b.id = d.batch_id), ''),
		COALESCE((SELECT COUNT(*) FROM signal_batch_events be WHERE be.batch_id = d.batch_id), 0)
		FROM signal_deliveries d JOIN signal_events e ON e.id = d.event_id
		ORDER BY d.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]WebhookDelivery, 0)
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(&d.ID, &d.Event.ID, &d.Event.Type, &d.Event.Severity, &d.Event.FeedID, &d.Event.OccurredAt, &d.Event.Reason,
			&d.DestinationID, &d.Status, &d.Attempts, &d.NextAt, &d.LastErrorCode, &d.BatchID, &d.DeliveryPolicy, &d.EventCount); err != nil {
			return nil, err
		}
		d.Event.DeliveryPolicy = d.DeliveryPolicy
		d.Event.EventCount = d.EventCount
		result = append(result, d)
	}
	return result, rows.Err()
}

func (s *Store) ListWebhookAttempts(ctx context.Context, deliveryID int64) ([]WebhookAttempt, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, delivery_id, number, started_at, finished_at, http_status, error_code FROM signal_delivery_attempts WHERE delivery_id = ? ORDER BY number`, deliveryID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]WebhookAttempt, 0)
	for rows.Next() {
		var a WebhookAttempt
		if err := rows.Scan(&a.ID, &a.DeliveryID, &a.Number, &a.StartedAt, &a.FinishedAt, &a.HTTPStatus, &a.ErrorCode); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

// PruneWebhookAttempts keeps the 90-day boundary for webhook attempts and also
// removes expired rule cooldowns and closed aggregate or digest batches.
func (s *Store) PruneWebhookAttempts(ctx context.Context) error {
	cutoff := webhookTime(s.now().Add(-90 * 24 * time.Hour))
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM signal_delivery_attempts WHERE started_at < ?`, cutoff); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM signal_cooldowns WHERE last_notified_at < ?`, cutoff); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM signal_batches WHERE flushed_at <> '' AND flushed_at < ?`, cutoff); err != nil {
		return err
	}
	return tx.Commit()
}
