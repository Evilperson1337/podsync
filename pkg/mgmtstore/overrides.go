package mgmtstore

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/override"
)

// SetOverride replaces one field's manual value while leaving the synced record untouched.
func (s *Store) SetOverride(ctx context.Context, target override.Target, field, value, source string) (override.Override, error) {
	f, v, err := override.Parse(target, field, value)
	if err != nil {
		return override.Override{}, err
	}
	if target.FeedID == "" || source == "" {
		return override.Override{}, errors.Wrap(override.ErrInvalid, "feed ID and source are required")
	}
	o := override.Override{Target: target, Field: f, Value: v, Source: source, SetAt: s.now().UTC()}
	_, err = s.db().ExecContext(ctx, `INSERT INTO metadata_overrides (feed_id, episode_id, field, value, source, set_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (feed_id, episode_id, field)
		DO UPDATE SET value = excluded.value, source = excluded.source, set_at = excluded.set_at, origin = 'manual'`,
		target.FeedID, target.EpisodeID, f, v, source, o.SetAt.Format(time.RFC3339Nano))
	return o, errors.Wrap(err, "save metadata override")
}

// ClearOverride removes one manual field, revealing its current synced value on the next read.
func (s *Store) ClearOverride(ctx context.Context, target override.Target, field override.Field) error {
	if target.FeedID == "" || !override.ValidField(target, field) {
		return override.ErrInvalid
	}
	_, err := s.db().ExecContext(ctx, `DELETE FROM metadata_overrides WHERE feed_id = ? AND episode_id = ? AND field = ?`, target.FeedID, target.EpisodeID, field)
	return errors.Wrap(err, "clear metadata override")
}

// ListOverrides reads every manual field for one feed, including its episodes.
func (s *Store) ListOverrides(ctx context.Context, feedID string) ([]override.Override, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT episode_id, field, value, source, set_at FROM metadata_overrides WHERE feed_id = ? ORDER BY episode_id, field`, feedID)
	if err != nil {
		return nil, errors.Wrap(err, "list metadata overrides")
	}
	defer rows.Close()
	var result []override.Override
	for rows.Next() {
		var o override.Override
		var timestamp string
		o.FeedID = feedID
		if err := rows.Scan(&o.EpisodeID, &o.Field, &o.Value, &o.Source, &timestamp); err != nil {
			return nil, errors.Wrap(err, "read metadata override")
		}
		o.SetAt, err = time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			return nil, errors.Wrap(err, "parse metadata override time")
		}
		result = append(result, o)
	}
	return result, errors.Wrap(rows.Err(), "list metadata overrides")
}

// GetOverride reads one field and reports false when it has no manual value.
func (s *Store) GetOverride(ctx context.Context, target override.Target, field override.Field) (override.Override, bool, error) {
	var o override.Override
	var timestamp string
	o.Target, o.Field = target, field
	err := s.db().QueryRowContext(ctx, `SELECT value, source, set_at FROM metadata_overrides WHERE feed_id = ? AND episode_id = ? AND field = ?`, target.FeedID, target.EpisodeID, field).
		Scan(&o.Value, &o.Source, &timestamp)
	if errors.Is(err, sql.ErrNoRows) {
		return override.Override{}, false, nil
	}
	if err != nil {
		return override.Override{}, false, errors.Wrap(err, "read metadata override")
	}
	o.SetAt, err = time.Parse(time.RFC3339Nano, timestamp)
	return o, err == nil, errors.Wrap(err, "parse metadata override time")
}
