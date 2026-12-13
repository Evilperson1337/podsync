package mgmtstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// PublicationSnapshot preserves rendered bytes before they are published. A staged snapshot's
// outcome is unknown after an interruption; only published means storage confirmed the write.
type PublicationSnapshot struct {
	ID        int64     `json:"id"`
	FeedID    string    `json:"feed_id"`
	Kind      string    `json:"kind"`
	SHA256    string    `json:"sha256"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	Content   string    `json:"content,omitempty"`
}

var ErrPublicationNotFound = errors.New("publication snapshot not found")

// BeginPublication snapshots the exact bytes before the storage write starts.
func (s *Store) BeginPublication(ctx context.Context, feedID, kind, content string) (int64, error) {
	if content == "" || (kind != "rss" && kind != "opml") || (kind == "rss" && feedID == "") || (kind == "opml" && feedID != "") {
		return 0, ErrInvalidHistory
	}
	hash := sha256.Sum256([]byte(content))
	result, err := s.db().ExecContext(ctx, `INSERT INTO publication_snapshots (feed_id, kind, content, sha256, created_at) VALUES (?, ?, ?, ?, ?)`, feedID, kind, content, hex.EncodeToString(hash[:]), s.now().UTC().UnixNano())
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// FinishPublication records the storage outcome without modifying the snapshot bytes.
func (s *Store) FinishPublication(ctx context.Context, id int64, published bool) error {
	state := "failed"
	if published {
		state = "published"
	}
	result, err := s.db().ExecContext(ctx, `UPDATE publication_snapshots SET state = ? WHERE id = ? AND state = 'staged'`, state, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return ErrPublicationNotFound
	}
	return err
}

// PublicationSnapshots lists retained revisions without their XML, newest first.
func (s *Store) PublicationSnapshots(ctx context.Context, feedID, kind string) ([]PublicationSnapshot, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, feed_id, kind, sha256, state, created_at FROM publication_snapshots WHERE feed_id = ? AND kind = ? ORDER BY id DESC`, feedID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PublicationSnapshot{}
	for rows.Next() {
		var item PublicationSnapshot
		var stamp int64
		if err := rows.Scan(&item.ID, &item.FeedID, &item.Kind, &item.SHA256, &item.State, &stamp); err != nil {
			return nil, err
		}
		item.CreatedAt = time.Unix(0, stamp).UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

// PublicationSnapshot retrieves a retained revision's exact XML.
func (s *Store) PublicationSnapshot(ctx context.Context, id int64) (PublicationSnapshot, error) {
	var item PublicationSnapshot
	var stamp int64
	err := s.db().QueryRowContext(ctx, `SELECT id, feed_id, kind, sha256, state, created_at, content FROM publication_snapshots WHERE id = ?`, id).Scan(&item.ID, &item.FeedID, &item.Kind, &item.SHA256, &item.State, &stamp, &item.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return item, ErrPublicationNotFound
	}
	item.CreatedAt = time.Unix(0, stamp).UTC()
	return item, err
}
