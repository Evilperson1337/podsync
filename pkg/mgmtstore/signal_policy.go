package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mxpv/podsync/pkg/signal"
)

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readSignalSettings(ctx context.Context, q rowQuerier) (signal.Settings, error) {
	settings := signal.DefaultSettings()
	var quiet, fallback int
	err := q.QueryRowContext(ctx, `SELECT quiet_hours_enabled, quiet_start_minute, quiet_end_minute, critical_fallback, digest_hour
		FROM signal_settings WHERE id = 1`).Scan(&quiet, &settings.QuietStartMinute, &settings.QuietEndMinute, &fallback, &settings.DigestHour)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, nil
	}
	if err != nil {
		return signal.Settings{}, err
	}
	settings.QuietHoursEnabled = quiet == 1
	settings.CriticalFallback = fallback == 1
	return settings, nil
}

func (s *Store) SignalSettings(ctx context.Context) (signal.Settings, error) {
	return readSignalSettings(ctx, s.db())
}

func (s *Store) SetSignalSettings(ctx context.Context, settings signal.Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	quiet, fallback := 0, 0
	if settings.QuietHoursEnabled {
		quiet = 1
	}
	if settings.CriticalFallback {
		fallback = 1
	}
	_, err := s.db().ExecContext(ctx, `INSERT INTO signal_settings
		(id, quiet_hours_enabled, quiet_start_minute, quiet_end_minute, critical_fallback, digest_hour)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			quiet_hours_enabled = excluded.quiet_hours_enabled,
			quiet_start_minute = excluded.quiet_start_minute,
			quiet_end_minute = excluded.quiet_end_minute,
			critical_fallback = excluded.critical_fallback,
			digest_hour = excluded.digest_hour`,
		quiet, settings.QuietStartMinute, settings.QuietEndMinute, fallback, settings.DigestHour)
	return err
}

func cooldownActive(ctx context.Context, tx *sql.Tx, ruleID int64, feedID string, kind signal.Type, at time.Time, cooldownSeconds int) (bool, error) {
	if cooldownSeconds <= 0 {
		return false, nil
	}
	var last string
	err := tx.QueryRowContext(ctx, `SELECT last_notified_at FROM signal_cooldowns
		WHERE rule_id = ? AND feed_id = ? AND type = ?`, ruleID, feedID, kind).Scan(&last)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	lastAt, err := time.Parse(time.RFC3339Nano, last)
	if err != nil {
		return false, fmt.Errorf("read cooldown time: %w", err)
	}
	return at.Sub(lastAt) < time.Duration(cooldownSeconds)*time.Second, nil
}

func markCooldown(ctx context.Context, tx *sql.Tx, ruleID int64, feedID string, kind signal.Type, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO signal_cooldowns (rule_id, feed_id, type, last_notified_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (rule_id, feed_id, type) DO UPDATE SET last_notified_at = excluded.last_notified_at`,
		ruleID, feedID, kind, webhookTime(at))
	return err
}

func insertImmediateTargets(ctx context.Context, tx *sql.Tx, event signal.Event, deliverAt string) (bool, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO signal_event_targets (event_id, destination_id, url_ref, deliver_at)
		SELECT ?, id, url_ref, ? FROM webhook_destinations WHERE enabled = 1`, event.ID, deliverAt)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func batchTargetCount(ctx context.Context, tx *sql.Tx, batchID int64) (int, error) {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batch_targets WHERE batch_id = ?`, batchID).Scan(&count)
	return count, err
}

func queueBatchEvent(ctx context.Context, tx *sql.Tx, rule signal.Rule, event signal.Event, settings signal.Settings, eventAt time.Time, eventTime string, notify bool) (bool, error) {
	var batchID int64
	var dueAt string
	err := tx.QueryRowContext(ctx, `SELECT id, due_at FROM signal_batches
		WHERE rule_id = ? AND feed_id = ? AND policy = ? AND flushed_at = ''`, rule.ID, event.FeedID, rule.Policy).
		Scan(&batchID, &dueAt)
	open := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if open && dueAt <= eventTime {
		if err := finalizeSignalBatches(ctx, tx, eventAt, settings); err != nil {
			return false, err
		}
		err = tx.QueryRowContext(ctx, `SELECT id, due_at FROM signal_batches
			WHERE rule_id = ? AND feed_id = ? AND policy = ? AND flushed_at = ''`, rule.ID, event.FeedID, rule.Policy).
			Scan(&batchID, &dueAt)
		open = err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
	}
	if open {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO signal_batch_events (batch_id, event_id) VALUES (?, ?)`, batchID, event.ID); err != nil {
			return false, err
		}
		count, err := batchTargetCount(ctx, tx, batchID)
		return count > 0, err
	}
	if !notify {
		return false, nil
	}
	active, err := cooldownActive(ctx, tx, rule.ID, event.FeedID, event.Type, eventAt, rule.CooldownSeconds)
	if err != nil || active {
		return false, err
	}
	due := settings.NextDigestAfter(eventAt)
	if rule.Policy == signal.PolicyAggregate {
		due = eventAt.Add(time.Duration(rule.EffectiveGroupWindow()) * time.Second)
	}
	due = settings.AdjustDueForQuiet(due, event.Severity)
	result, err := tx.ExecContext(ctx, `INSERT INTO signal_batches
		(rule_id, feed_id, policy, event_type, severity, opened_at, due_at, cooldown_seconds)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		rule.ID, event.FeedID, rule.Policy, event.Type, event.Severity, eventTime, webhookTime(due), rule.CooldownSeconds)
	if err != nil {
		return false, err
	}
	batchID, err = result.LastInsertId()
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO signal_batch_targets (batch_id, destination_id, url_ref)
		SELECT ?, id, url_ref FROM webhook_destinations WHERE enabled = 1`, batchID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO signal_batch_events (batch_id, event_id) VALUES (?, ?)`, batchID, event.ID); err != nil {
		return false, err
	}
	count, err := batchTargetCount(ctx, tx, batchID)
	return count > 0, err
}

// finalizeSignalBatches turns due aggregate and digest batches into durable
// deliveries. A batch is closed in the same transaction that snapshots its
// targets and creates its delivery rows, so a retry or restart cannot duplicate
// or lose it.
func finalizeSignalBatches(ctx context.Context, tx *sql.Tx, now time.Time, settings signal.Settings) error {
	nowText := webhookTime(now)
	rows, err := tx.QueryContext(ctx, `SELECT id, rule_id, feed_id, policy, severity, due_at, cooldown_seconds
		FROM signal_batches WHERE flushed_at = '' AND due_at <= ? ORDER BY due_at, id`, nowText)
	if err != nil {
		return err
	}
	type dueBatch struct {
		id, ruleID      int64
		feedID, policy  string
		severity        signal.Severity
		dueAt           string
		cooldownSeconds int
	}
	batches := make([]dueBatch, 0)
	for rows.Next() {
		var b dueBatch
		if err := rows.Scan(&b.id, &b.ruleID, &b.feedID, &b.policy, &b.severity, &b.dueAt, &b.cooldownSeconds); err != nil {
			_ = rows.Close()
			return err
		}
		batches = append(batches, b)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, b := range batches {
		if b.severity != signal.Critical && settings.QuietActive(now) {
			next := webhookTime(settings.QuietEnd(now))
			if _, err := tx.ExecContext(ctx, `UPDATE signal_batches SET due_at = ? WHERE id = ? AND flushed_at = ''`, next, b.id); err != nil {
				return err
			}
			continue
		}
		var anchor string
		err := tx.QueryRowContext(ctx, `SELECT event_id FROM signal_batch_events WHERE batch_id = ? ORDER BY rowid LIMIT 1`, b.id).Scan(&anchor)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM signal_batches WHERE id = ?`, b.id); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE signal_batches SET flushed_at = ?, delivery_event_id = ?
			WHERE id = ? AND flushed_at = ''`, nowText, anchor, b.id)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO signal_event_targets (event_id, destination_id, url_ref, deliver_at)
			SELECT ?, destination_id, url_ref, ? FROM signal_batch_targets WHERE batch_id = ?`, anchor, b.dueAt, b.id); err != nil {
			return err
		}
		inserted, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO signal_deliveries
			(event_id, destination_id, url_ref, status, batch_id, attempts, next_at, created_at, updated_at)
			SELECT ?, destination_id, url_ref, 'pending', ?, 0, ?, ?, ? FROM signal_batch_targets WHERE batch_id = ?`,
			anchor, b.id, b.dueAt, nowText, nowText, b.id)
		if err != nil {
			return err
		}
		count, err := inserted.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 || b.cooldownSeconds <= 0 {
			continue
		}
		eventRows, err := tx.QueryContext(ctx, `SELECT DISTINCT e.type FROM signal_batch_events be
			JOIN signal_events e ON e.id = be.event_id WHERE be.batch_id = ? ORDER BY e.type`, b.id)
		if err != nil {
			return err
		}
		kinds := make([]signal.Type, 0)
		for eventRows.Next() {
			var kind signal.Type
			if err := eventRows.Scan(&kind); err != nil {
				_ = eventRows.Close()
				return err
			}
			kinds = append(kinds, kind)
		}
		err = eventRows.Err()
		_ = eventRows.Close()
		if err != nil {
			return err
		}
		for _, kind := range kinds {
			if err := markCooldown(ctx, tx, b.ruleID, b.feedID, kind, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func loadBatchPayload(ctx context.Context, tx *sql.Tx, delivery *WebhookDelivery) error {
	if delivery.BatchID == 0 {
		return nil
	}
	var policy string
	err := tx.QueryRowContext(ctx, `SELECT policy FROM signal_batches WHERE id = ?`, delivery.BatchID).Scan(&policy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.id, e.type, e.severity, e.feed_id, e.occurred_at, e.reason
		FROM signal_batch_events be JOIN signal_events e ON e.id = be.event_id
		WHERE be.batch_id = ? ORDER BY e.rowid`, delivery.BatchID)
	if err != nil {
		return err
	}
	details := make([]signal.EventSummary, 0)
	for rows.Next() {
		var item signal.EventSummary
		if err := rows.Scan(&item.ID, &item.Type, &item.Severity, &item.FeedID, &item.OccurredAt, &item.Reason); err != nil {
			_ = rows.Close()
			return err
		}
		details = append(details, item)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	delivery.DeliveryPolicy = policy
	delivery.EventCount = len(details)
	delivery.Event.DeliveryPolicy = policy
	delivery.Event.EventCount = len(details)
	delivery.Event.Events = details
	return nil
}
