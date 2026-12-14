package mgmtstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/mxpv/podsync/pkg/signal"
)

// EmitSignal commits the event, its matching rules, and a delivery outbox pointer together.
// The pointer carries only the stable event ID; P7-2 owns delivery and retries.
func (s *Store) EmitSignal(ctx context.Context, kind signal.Type, feedID string) (signal.Event, error) {
	event, err := s.newSignal(kind, feedID)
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

func (s *Store) newSignal(kind signal.Type, feedID string) (signal.Event, error) {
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
	return signal.Event{ID: hex.EncodeToString(id[:]), Type: kind, Severity: definition.Severity, FeedID: feedID, OccurredAt: webhookTime(s.now())}, nil
}

func recordSignal(ctx context.Context, tx *sql.Tx, event signal.Event) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO signal_events (id, type, severity, feed_id, occurred_at) VALUES (?, ?, ?, ?, ?)`, event.ID, event.Type, event.Severity, event.FeedID, event.OccurredAt); err != nil {
		return err
	}
	incidentID, notify, err := recordIncident(ctx, tx, event)
	if err != nil {
		return err
	}
	rules, err := signalRules(ctx, tx)
	if err != nil {
		return err
	}
	matched := false
	for _, rule := range rules {
		if !rule.Matches(event) {
			continue
		}
		matched = true
		snapshot, err := json.Marshal(rule)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO signal_matches (event_id, rule_id, rule_snapshot) VALUES (?, ?, ?)`, event.ID, rule.ID, string(snapshot)); err != nil {
			return err
		}
	}
	if matched && notify {
		inserted, err := tx.ExecContext(ctx, `INSERT INTO signal_event_targets (event_id, destination_id, url_ref)
				SELECT ?, id, url_ref FROM webhook_destinations WHERE enabled = 1`, event.ID)
		if err != nil {
			return err
		}
		count, err := inserted.RowsAffected()
		if err != nil {
			return err
		}
		if count > 0 && incidentID != 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE signal_incidents SET alerted_event_id = ? WHERE id = ? AND alerted_event_id = ''`, event.ID, incidentID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) ListSignals(ctx context.Context, limit int) ([]signal.Event, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	// rowid reflects commit order even for events written by older versions with variable-width
	// timestamp fractions, which do not sort correctly as TEXT within the same second.
	rows, err := s.db().QueryContext(ctx, `SELECT id, type, severity, feed_id, occurred_at FROM signal_events ORDER BY rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]signal.Event, 0)
	for rows.Next() {
		var event signal.Event
		if err := rows.Scan(&event.ID, &event.Type, &event.Severity, &event.FeedID, &event.OccurredAt); err != nil {
			return nil, err
		}
		result = append(result, event)
	}
	return result, rows.Err()
}

func signalRules(ctx context.Context, tx *sql.Tx) ([]signal.Rule, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name, types, feed_id, min_severity, enabled FROM signal_rules ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	rules := make([]signal.Rule, 0)
	for rows.Next() {
		var rule signal.Rule
		var raw string
		if err := rows.Scan(&rule.ID, &rule.Name, &raw, &rule.FeedID, &rule.MinSeverity, &rule.Enabled); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &rule.Types); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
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

func (s *Store) SaveSignalRule(ctx context.Context, rule signal.Rule) (signal.Rule, error) {
	if err := rule.Validate(); err != nil {
		return signal.Rule{}, err
	}
	raw, err := json.Marshal(rule.Types)
	if err != nil {
		return signal.Rule{}, err
	}
	if rule.ID == 0 {
		result, err := s.db().ExecContext(ctx, `INSERT INTO signal_rules (name, types, feed_id, min_severity, enabled) VALUES (?, ?, ?, ?, ?)`, rule.Name, string(raw), rule.FeedID, rule.MinSeverity, rule.Enabled)
		if err != nil {
			return signal.Rule{}, err
		}
		rule.ID, err = result.LastInsertId()
		return rule, err
	}
	result, err := s.db().ExecContext(ctx, `UPDATE signal_rules SET name = ?, types = ?, feed_id = ?, min_severity = ?, enabled = ? WHERE id = ?`, rule.Name, string(raw), rule.FeedID, rule.MinSeverity, rule.Enabled, rule.ID)
	if err != nil {
		return signal.Rule{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return signal.Rule{}, err
	}
	if count == 0 {
		return signal.Rule{}, sql.ErrNoRows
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
