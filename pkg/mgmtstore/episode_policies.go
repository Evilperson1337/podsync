package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// EpisodePolicy keeps administrator choices separate from the episode's synced lifecycle.
// Revision zero represents an episode with no administrator choices yet.
type EpisodePolicy struct {
	Protected   bool  `json:"protected"`
	Unpublished bool  `json:"unpublished"`
	Revision    int64 `json:"revision"`
}

var ErrEpisodePolicyConflict = errors.New("episode policy changed")

// EpisodePolicies returns the administrator choices for one feed.
func (s *Store) EpisodePolicies(ctx context.Context, feedID string) (map[string]EpisodePolicy, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT episode_id, protected, unpublished, revision FROM episode_policies WHERE feed_id = ?`, feedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	policies := map[string]EpisodePolicy{}
	for rows.Next() {
		var id string
		var policy EpisodePolicy
		if err := rows.Scan(&id, &policy.Protected, &policy.Unpublished, &policy.Revision); err != nil {
			return nil, err
		}
		policies[id] = policy
	}
	return policies, rows.Err()
}

// ChangeEpisodePolicy changes one choice and appends its audit records in the same transaction.
func (s *Store) ChangeEpisodePolicy(ctx context.Context, feedID, episodeID, action, actor string, revision int64) (EpisodePolicy, error) {
	if feedID == "" || episodeID == "" || actor == "" || revision < 0 {
		return EpisodePolicy{}, ErrInvalidHistory
	}
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return EpisodePolicy{}, err
	}
	defer tx.Rollback()
	var policy EpisodePolicy
	err = tx.QueryRowContext(ctx, `SELECT protected, unpublished, revision FROM episode_policies WHERE feed_id = ? AND episode_id = ?`, feedID, episodeID).Scan(&policy.Protected, &policy.Unpublished, &policy.Revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return EpisodePolicy{}, err
	}
	if policy.Revision != revision {
		return policy, ErrEpisodePolicyConflict
	}
	var reason string
	switch action {
	case "protect":
		policy.Protected, reason = true, "protected from cleanup"
	case "unprotect":
		policy.Protected, reason = false, "normal cleanup restored"
	case "unpublish":
		policy.Unpublished, reason = true, "manually unpublished; media retained for undo"
	case "undo_unpublish":
		policy.Unpublished, reason = false, "manual unpublish undone"
	default:
		return EpisodePolicy{}, ErrInvalidHistory
	}
	policy.Revision++
	now := s.now().UTC()
	if _, err := tx.ExecContext(ctx, `INSERT INTO episode_policies (feed_id, episode_id, protected, unpublished, revision, updated_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (feed_id, episode_id) DO UPDATE SET protected = excluded.protected, unpublished = excluded.unpublished, revision = excluded.revision, updated_at = excluded.updated_at`, feedID, episodeID, policy.Protected, policy.Unpublished, policy.Revision, now.Format(time.RFC3339Nano)); err != nil {
		return EpisodePolicy{}, err
	}
	executionID := fmt.Sprintf("ledger:%s:%s:%d:%d", feedID, episodeID, policy.Revision, now.UnixNano())
	if _, err := tx.ExecContext(ctx, `INSERT INTO execution_history (execution_id, feed_id, event, detail, recorded_at) VALUES (?, ?, 'started', 'episode ledger action', ?)`, executionID, feedID, now.UnixNano()); err != nil {
		return EpisodePolicy{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO episode_decision_history (execution_id, feed_id, episode_id, reason_code, reason, source, recorded_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, executionID, feedID, episodeID, "manual_"+action, reason, actor, now.UnixNano()); err != nil {
		return EpisodePolicy{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO execution_history (execution_id, feed_id, event, detail, recorded_at) VALUES (?, ?, 'succeeded', 'episode ledger action saved', ?)`, executionID, feedID, now.UnixNano()); err != nil {
		return EpisodePolicy{}, err
	}
	return policy, tx.Commit()
}
