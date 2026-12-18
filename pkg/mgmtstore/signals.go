package mgmtstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mxpv/podsync/pkg/signal"
)

// EmitSignal commits the event, its matching rules, and a delivery outbox pointer together.
// The pointer carries only the stable event ID; P7-2 owns delivery and retries.
func (s *Store) EmitSignal(ctx context.Context, kind signal.Type, feedID string) (signal.Event, error) {
	return s.EmitSignalWithReason(ctx, kind, feedID, "")
}

// EmitSignalWithReason records an event with an optional reason code that a
// rule's reason filter can match. Existing producers keep EmitSignal.
func (s *Store) EmitSignalWithReason(ctx context.Context, kind signal.Type, feedID, reason string) (signal.Event, error) {
	event, err := s.newSignal(kind, feedID, reason)
	if err != nil {
		return signal.Event{}, err
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		return recordSignal(ctx, tx, event)
	}, Event{Kind: "signal.event", Payload: []byte(event.ID)})
	if err != nil {
		return signal.Event{}, err
	}
	return event, nil
}

func (s *Store) newSignal(kind signal.Type, feedID, reason string) (signal.Event, error) {
	definition, ok := signal.Lookup(kind)
	if !ok {
		return signal.Event{}, fmt.Errorf("unknown event type %q", kind)
	}
	if definition.FeedScoped && feedID == "" {
		return signal.Event{}, fmt.Errorf("event %q requires a feed ID", kind)
	}
	if !definition.FeedScoped && feedID != "" {
		return signal.Event{}, fmt.Errorf("event %q cannot have a feed ID", kind)
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return signal.Event{}, fmt.Errorf("create event ID: %w", err)
	}
	return signal.Event{ID: hex.EncodeToString(id[:]), Type: kind, Severity: definition.Severity, FeedID: feedID, OccurredAt: webhookTime(s.now()), Reason: reason}, nil
}

func recordSignal(ctx context.Context, tx *sql.Tx, event signal.Event) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO signal_events (id, type, severity, feed_id, occurred_at, reason)
		VALUES (?, ?, ?, ?, ?, ?)`, event.ID, event.Type, event.Severity, event.FeedID, event.OccurredAt, event.Reason); err != nil {
		return err
	}
	incidentID, notify, err := recordIncident(ctx, tx, event)
	if err != nil {
		return err
	}
	settings, err := readSignalSettings(ctx, tx)
	if err != nil {
		return err
	}
	rules, err := signalRules(ctx, tx)
	if err != nil {
		return err
	}
	eventAt, err := time.Parse(time.RFC3339Nano, event.OccurredAt)
	if err != nil {
		return fmt.Errorf("read event time: %w", err)
	}
	matched := signal.SelectMatchingRules(rules, event)
	critical := event.Severity == signal.Critical
	fallback := false
	if critical && len(matched) == 0 && settings.CriticalFallback {
		matched = append(matched, signal.Rule{
			ID:          0,
			Name:        "Critical fallback",
			Types:       []signal.Type{event.Type},
			MinSeverity: signal.Critical,
			Enabled:     true,
			Policy:      signal.PolicyImmediate,
		})
		fallback = true
	}
	for i := range matched {
		matched[i] = matched[i].Normalize()
		snapshot, err := json.Marshal(matched[i])
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO signal_matches (event_id, rule_id, rule_snapshot) VALUES (?, ?, ?)`, event.ID, matched[i].ID, string(snapshot)); err != nil {
			return err
		}
	}
	if len(matched) == 0 {
		return nil
	}
	rule := matched[0]
	// A critical event bypasses suppress, cooldown, quiet hours, aggregation,
	// digests and incident alert deduplication. A missing rule falls back to all
	// enabled destinations when the critical fallback setting is on.
	if fallback || critical {
		queued, err := insertImmediateTargets(ctx, tx, event, "")
		if err != nil {
			return err
		}
		if queued && incidentID != 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE signal_incidents SET alerted_event_id = ? WHERE id = ? AND alerted_event_id = ''`, event.ID, incidentID); err != nil {
				return err
			}
		}
		return nil
	}
	switch rule.Policy {
	case signal.PolicySuppress:
		return nil
	case signal.PolicyAggregate, signal.PolicyDigest:
		queued, err := queueBatchEvent(ctx, tx, rule, event, settings, eventAt, event.OccurredAt, notify)
		if err != nil {
			return err
		}
		if queued && incidentID != 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE signal_incidents SET alerted_event_id = ? WHERE id = ? AND alerted_event_id = ''`, event.ID, incidentID); err != nil {
				return err
			}
		}
		return nil
	default:
		if !notify {
			return nil
		}
		active, err := cooldownActive(ctx, tx, rule.ID, event.FeedID, event.Type, eventAt, rule.CooldownSeconds)
		if err != nil || active {
			return err
		}
		deliverAt := ""
		if settings.QuietActive(eventAt) {
			deliverAt = webhookTime(settings.QuietEnd(eventAt))
		}
		queued, err := insertImmediateTargets(ctx, tx, event, deliverAt)
		if err != nil {
			return err
		}
		if queued {
			if rule.CooldownSeconds > 0 {
				if err := markCooldown(ctx, tx, rule.ID, event.FeedID, event.Type, eventAt); err != nil {
					return err
				}
			}
			if incidentID != 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE signal_incidents SET alerted_event_id = ? WHERE id = ? AND alerted_event_id = ''`, event.ID, incidentID); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

func (s *Store) ListSignals(ctx context.Context, limit int) ([]signal.Event, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	// rowid reflects commit order even for events written by older versions with variable-width
	// timestamp fractions, which do not sort correctly as TEXT within the same second.
	rows, err := s.db().QueryContext(ctx, `SELECT id, type, severity, feed_id, occurred_at, reason FROM signal_events ORDER BY rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]signal.Event, 0)
	for rows.Next() {
		var event signal.Event
		if err := rows.Scan(&event.ID, &event.Type, &event.Severity, &event.FeedID, &event.OccurredAt, &event.Reason); err != nil {
			return nil, err
		}
		result = append(result, event)
	}
	return result, rows.Err()
}

func signalRules(ctx context.Context, tx *sql.Tx) ([]signal.Rule, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name, types, feed_id, min_severity, enabled, policy, group_window_seconds, cooldown_seconds, reason FROM signal_rules ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	rules := make([]signal.Rule, 0)
	for rows.Next() {
		var rule signal.Rule
		var raw string
		if err := rows.Scan(&rule.ID, &rule.Name, &raw, &rule.FeedID, &rule.MinSeverity, &rule.Enabled,
			&rule.Policy, &rule.GroupWindowSeconds, &rule.CooldownSeconds, &rule.Reason); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &rule.Types); err != nil {
			return nil, err
		}
		rules = append(rules, rule.Normalize())
	}
	return rules, rows.Err()
}

func (s *Store) ListSignalRules(ctx context.Context) ([]signal.Rule, error) {
	tx, err := s.db().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	return signalRules(ctx, tx)
}

func writeSignalRule(ctx context.Context, tx *sql.Tx, rule *signal.Rule) error {
	raw, err := json.Marshal(rule.Types)
	if err != nil {
		return err
	}
	if rule.ID == 0 {
		result, err := tx.ExecContext(ctx, `INSERT INTO signal_rules
			(name, types, feed_id, min_severity, enabled, policy, group_window_seconds, cooldown_seconds, reason)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rule.Name, string(raw), rule.FeedID, rule.MinSeverity, rule.Enabled, rule.Policy, rule.GroupWindowSeconds, rule.CooldownSeconds, rule.Reason)
		if err != nil {
			return err
		}
		rule.ID, err = result.LastInsertId()
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE signal_rules SET name = ?, types = ?, feed_id = ?, min_severity = ?, enabled = ?,
		policy = ?, group_window_seconds = ?, cooldown_seconds = ?, reason = ? WHERE id = ?`,
		rule.Name, string(raw), rule.FeedID, rule.MinSeverity, rule.Enabled, rule.Policy, rule.GroupWindowSeconds, rule.CooldownSeconds, rule.Reason, rule.ID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SaveSignalRule validates and stores a rule. Conflicts are checked inside the
// same transaction as the write, so a refused rule stores nothing.
func (s *Store) SaveSignalRule(ctx context.Context, rule signal.Rule) (signal.Rule, error) {
	rule = rule.Normalize()
	if err := rule.Validate(); err != nil {
		return signal.Rule{}, err
	}
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return signal.Rule{}, err
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := signalRules(ctx, tx)
	if err != nil {
		return signal.Rule{}, err
	}
	if rule.ID != 0 {
		found := false
		for _, item := range existing {
			if item.ID == rule.ID {
				found = true
				break
			}
		}
		if !found {
			return signal.Rule{}, sql.ErrNoRows
		}
	}
	if err := signal.CheckRuleConflicts(rule, existing); err != nil {
		return signal.Rule{}, err
	}
	if err := writeSignalRule(ctx, tx, &rule); err != nil {
		return signal.Rule{}, err
	}
	if err := tx.Commit(); err != nil {
		return signal.Rule{}, err
	}
	return rule, nil
}

func (s *Store) DeleteSignalRule(ctx context.Context, id int64) error {
	_, err := s.db().ExecContext(ctx, `DELETE FROM signal_rules WHERE id = ?`, id)
	return err
}

func (s *Store) MatchedSignalRuleIDs(ctx context.Context, eventID string) ([]int64, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT rule_id FROM signal_matches WHERE event_id = ? ORDER BY rule_id`, eventID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// MatchedSignalRules returns the event-time rule snapshots. Edits and deletion do not
// rewrite past matches; P7-2 can decide how to map them to destinations.
func (s *Store) MatchedSignalRules(ctx context.Context, eventID string) ([]signal.Rule, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT rule_snapshot FROM signal_matches WHERE event_id = ? ORDER BY rule_id`, eventID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	rules := make([]signal.Rule, 0)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var rule signal.Rule
		if err := json.Unmarshal([]byte(raw), &rule); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}
