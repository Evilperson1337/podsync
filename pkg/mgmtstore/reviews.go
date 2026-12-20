package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mxpv/podsync/pkg/override"
)

var (
	ErrReviewNotFound = errors.New("metadata review not found")
	ErrReviewConflict = errors.New("metadata review changed")
)

// Review is one proposed RSS value and its independent decision.
type Review struct {
	override.Target
	Field          override.Field `json:"field"`
	SourceValue    string         `json:"source_value"`
	CandidateValue string         `json:"candidate_value"`
	Status         string         `json:"status"`
	Revision       int64          `json:"revision"`
	ProposedAt     time.Time      `json:"proposed_at"`
	DecidedAt      *time.Time     `json:"decided_at,omitempty"`
	DecidedBy      string         `json:"decided_by,omitempty"`
}

// ReviewEnabled reports whether RSS values wait for decisions for this feed.
func (s *Store) ReviewEnabled(ctx context.Context, feedID string) (bool, error) {
	var enabled int
	err := s.db().QueryRowContext(ctx, `SELECT enabled FROM metadata_review_feeds WHERE feed_id = ?`, feedID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return enabled == 1, err
}

// SetReviewEnabled changes a feed's review policy. Disabling discards pending proposals and the
// overrides approved from them, so the next sync restores the legacy automatic RSS behavior.
func (s *Store) SetReviewEnabled(ctx context.Context, feedID string, enabled bool) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	value := 0
	if enabled {
		value = 1
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO metadata_review_feeds (feed_id, enabled) VALUES (?, ?) ON CONFLICT (feed_id) DO UPDATE SET enabled = excluded.enabled`, feedID, value); err != nil {
		return err
	}
	if !enabled {
		if _, err = tx.ExecContext(ctx, `DELETE FROM metadata_overrides WHERE feed_id = ? AND origin = 'review'`, feedID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM metadata_reviews WHERE feed_id = ?`, feedID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveReviewCandidates replaces the current set of candidates after a successful RSS match.
// Unchanged candidates keep their decisions. A changed candidate becomes pending again and loses
// its prior approved override. The entire update is atomic.
func (s *Store) SaveReviewCandidates(ctx context.Context, feedID string, matched []string, candidates []Review) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	stamp := s.now().UTC().Format(time.RFC3339Nano)
	for _, c := range candidates {
		if c.FeedID != feedID || c.EpisodeID == "" || !override.ValidField(c.Target, c.Field) || c.Field == override.FieldOrder || c.CandidateValue == "" {
			return override.ErrInvalid
		}
		key := c.EpisodeID + "\x00" + string(c.Field)
		if seen[key] {
			return override.ErrInvalid
		}
		seen[key] = true
		var oldSource, oldCandidate string
		err := tx.QueryRowContext(ctx, `SELECT source_value, candidate_value FROM metadata_reviews WHERE feed_id = ? AND episode_id = ? AND field = ?`, feedID, c.EpisodeID, c.Field).Scan(&oldSource, &oldCandidate)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		changed := err == nil && (oldSource != c.SourceValue || oldCandidate != c.CandidateValue)
		if changed {
			if _, err := tx.ExecContext(ctx, `DELETE FROM metadata_overrides WHERE feed_id = ? AND episode_id = ? AND field = ? AND origin = 'review'`, feedID, c.EpisodeID, c.Field); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO metadata_reviews (feed_id, episode_id, field, source_value, candidate_value, proposed_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (feed_id, episode_id, field) DO UPDATE SET
			source_value = excluded.source_value, candidate_value = excluded.candidate_value,
			status = CASE WHEN source_value <> excluded.source_value OR candidate_value <> excluded.candidate_value THEN 'pending' ELSE status END,
			revision = CASE WHEN source_value <> excluded.source_value OR candidate_value <> excluded.candidate_value THEN revision + 1 ELSE revision END,
			proposed_at = CASE WHEN source_value <> excluded.source_value OR candidate_value <> excluded.candidate_value THEN excluded.proposed_at ELSE proposed_at END,
			decided_at = CASE WHEN source_value <> excluded.source_value OR candidate_value <> excluded.candidate_value THEN NULL ELSE decided_at END,
			decided_by = CASE WHEN source_value <> excluded.source_value OR candidate_value <> excluded.candidate_value THEN NULL ELSE decided_by END`,
			feedID, c.EpisodeID, c.Field, c.SourceValue, c.CandidateValue, stamp); err != nil {
			return err
		}
	}
	for _, episodeID := range matched {
		for _, field := range []override.Field{override.FieldTitle, override.FieldDescription, override.FieldArtwork, override.FieldAuthor} {
			if seen[episodeID+"\x00"+string(field)] {
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM metadata_overrides WHERE feed_id = ? AND episode_id = ? AND field = ? AND origin = 'review'`, feedID, episodeID, field); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM metadata_reviews WHERE feed_id = ? AND episode_id = ? AND field = ?`, feedID, episodeID, field); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Reviews lists review fields for a feed, or the pending queue across all feeds when feedID is empty.
func (s *Store) Reviews(ctx context.Context, feedID string) ([]Review, error) {
	query := `SELECT feed_id, episode_id, field, source_value, candidate_value, status, revision, proposed_at, decided_at, decided_by FROM metadata_reviews`
	args := []any{}
	if feedID == "" {
		query += ` WHERE status = 'pending'`
	} else {
		query += ` WHERE feed_id = ?`
		args = append(args, feedID)
	}
	query += ` ORDER BY proposed_at DESC, feed_id, episode_id, field`
	rows, err := s.db().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Review
	for rows.Next() {
		var r Review
		var proposed string
		var decided, by sql.NullString
		if err := rows.Scan(&r.FeedID, &r.EpisodeID, &r.Field, &r.SourceValue, &r.CandidateValue, &r.Status, &r.Revision, &proposed, &decided, &by); err != nil {
			return nil, err
		}
		r.ProposedAt, err = time.Parse(time.RFC3339Nano, proposed)
		if err != nil {
			return nil, err
		}
		if decided.Valid {
			at, err := time.Parse(time.RFC3339Nano, decided.String)
			if err != nil {
				return nil, err
			}
			r.DecidedAt = &at
		}
		r.DecidedBy = by.String
		result = append(result, r)
	}
	return result, rows.Err()
}

// DecideReview changes one field at its observed revision. An approval and its override share one
// transaction, so a crash cannot leave an approved badge without an effective value.
func (s *Store) DecideReview(ctx context.Context, target override.Target, field override.Field, revision int64, status, actor string) error {
	if target.FeedID == "" || target.EpisodeID == "" || !override.ValidField(target, field) || field == override.FieldOrder || revision < 1 || actor == "" || (status != "approved" && status != "rejected" && status != "pending") {
		return override.ErrInvalid
	}
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var candidate string
	var current int64
	err = tx.QueryRowContext(ctx, `SELECT candidate_value, revision FROM metadata_reviews WHERE feed_id = ? AND episode_id = ? AND field = ?`, target.FeedID, target.EpisodeID, field).Scan(&candidate, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrReviewNotFound
	}
	if err != nil {
		return err
	}
	if current != revision {
		return ErrReviewConflict
	}
	stamp := s.now().UTC().Format(time.RFC3339Nano)
	if status == "approved" {
		var cleaned string
		_, cleaned, err = override.Parse(target, string(field), candidate)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO metadata_overrides (feed_id, episode_id, field, value, source, set_at, origin) VALUES (?, ?, ?, ?, ?, ?, 'review') ON CONFLICT (feed_id, episode_id, field) DO UPDATE SET value = excluded.value, source = excluded.source, set_at = excluded.set_at, origin = 'review'`, target.FeedID, target.EpisodeID, field, cleaned, actor, stamp)
	} else {
		_, err = tx.ExecContext(ctx, `DELETE FROM metadata_overrides WHERE feed_id = ? AND episode_id = ? AND field = ? AND origin = 'review'`, target.FeedID, target.EpisodeID, field)
	}
	if err != nil {
		return err
	}
	var decidedAt, decidedBy any = stamp, actor
	if status == "pending" {
		decidedAt, decidedBy = nil, nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE metadata_reviews SET status = ?, revision = revision + 1, decided_at = ?, decided_by = ? WHERE feed_id = ? AND episode_id = ? AND field = ?`, status, decidedAt, decidedBy, target.FeedID, target.EpisodeID, field)
	if err != nil {
		return err
	}
	return tx.Commit()
}
