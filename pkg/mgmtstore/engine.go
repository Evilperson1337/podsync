package mgmtstore

import (
	"context"
	"database/sql"
	"time"
)

// EngineSystem names the deployment's own downloader binary: downloader.custom_binary, or yt-dlp
// found on PATH. It is always available, and is never stored or pruned.
const EngineSystem = "system"

// EngineVersion is a downloader binary the Engine Room keeps on disk.
type EngineVersion struct {
	ID          string // what the binary's --version printed
	SHA256      string
	InstalledAt time.Time
}

// EngineState is the kept versions, newest first, and which binary runs.
type EngineState struct {
	Versions []EngineVersion
	Active   string // a kept version's ID, or EngineSystem
	Pinned   bool   // Active is held: never pruned and never replaced by a self-update
}

// Engine history actions.
const (
	EngineInstalled  = "installed"
	EnginePruned     = "pruned"
	EngineRolledBack = "rolled_back"
	EnginePinned     = "pinned"
	EngineUnpinned   = "unpinned"
)

// EngineEvent is one recorded Engine Room change.
type EngineEvent struct {
	ID         int64
	Action     string
	Version    string
	Previous   string // the binary that ran before, when the change switched binaries
	Detail     string
	Actor      string // the administrator, or "" for self-update
	RecordedAt time.Time
}

// EngineChange is the next Engine Room state, written in one transaction: a version added,
// versions removed, the active binary and pin, and the history that explains them.
type EngineChange struct {
	Install *EngineVersion
	Remove  []string
	Active  string
	Pinned  bool
	Events  []EngineEvent
}

// EngineState reads the kept versions and the active binary.
func (s *Store) EngineState(ctx context.Context) (EngineState, error) {
	var state EngineState
	var active sql.NullString
	if err := s.db().QueryRowContext(ctx, `SELECT active, pinned FROM engine_state WHERE id = 1`).Scan(&active, &state.Pinned); err != nil {
		return EngineState{}, err
	}
	state.Active = EngineSystem
	if active.Valid {
		state.Active = active.String
	}
	rows, err := s.db().QueryContext(ctx, `SELECT id, sha256, installed_at FROM engine_versions ORDER BY installed_at DESC, id DESC`)
	if err != nil {
		return EngineState{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var version EngineVersion
		var stamp int64
		if err := rows.Scan(&version.ID, &version.SHA256, &stamp); err != nil {
			return EngineState{}, err
		}
		version.InstalledAt = time.Unix(0, stamp).UTC()
		state.Versions = append(state.Versions, version)
	}
	return state, rows.Err()
}

// ApplyEngineChange writes a change. The database refuses one that removes the active version.
func (s *Store) ApplyEngineChange(ctx context.Context, change EngineChange) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if v := change.Install; v != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO engine_versions (id, sha256, installed_at) VALUES (?, ?, ?)`, v.ID, v.SHA256, v.InstalledAt.UTC().UnixNano()); err != nil {
			return err
		}
	}
	var active any
	if change.Active != EngineSystem {
		active = change.Active
	}
	if _, err := tx.ExecContext(ctx, `UPDATE engine_state SET active = ?, pinned = ? WHERE id = 1`, active, change.Pinned); err != nil {
		return err
	}
	for _, id := range change.Remove {
		if _, err := tx.ExecContext(ctx, `DELETE FROM engine_versions WHERE id = ?`, id); err != nil {
			return err
		}
	}
	now := s.now().UTC().UnixNano()
	for _, event := range change.Events {
		if _, err := tx.ExecContext(ctx, `INSERT INTO engine_history (action, version, previous, detail, actor, recorded_at) VALUES (?, ?, ?, ?, ?, ?)`,
			event.Action, event.Version, event.Previous, event.Detail, event.Actor, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// EngineHistory returns the newest Engine Room changes first, at most limit of them.
func (s *Store) EngineHistory(ctx context.Context, limit int) ([]EngineEvent, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, action, version, previous, detail, actor, recorded_at FROM engine_history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []EngineEvent
	for rows.Next() {
		var event EngineEvent
		var stamp int64
		if err := rows.Scan(&event.ID, &event.Action, &event.Version, &event.Previous, &event.Detail, &event.Actor, &stamp); err != nil {
			return nil, err
		}
		event.RecordedAt = time.Unix(0, stamp).UTC()
		events = append(events, event)
	}
	return events, rows.Err()
}
