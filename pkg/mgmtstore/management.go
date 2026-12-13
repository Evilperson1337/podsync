package mgmtstore

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
)

// SettingsRecord is the global management settings as the store holds them.
type SettingsRecord struct {
	Settings string // current, canonical keys only, as a TOML document
	Imported string // what the configuration file said at the last import
	Revision int64
}

// Settings returns the global management settings. ok is false before the first import.
func (s *Store) Settings(ctx context.Context) (record SettingsRecord, ok bool, err error) {
	err = s.db().QueryRowContext(ctx, `SELECT settings, imported, revision FROM management_settings WHERE id = 1`).
		Scan(&record.Settings, &record.Imported, &record.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return SettingsRecord{}, false, nil
	}
	if err != nil {
		return SettingsRecord{}, false, errors.Wrap(err, "read management settings")
	}
	return record, true, nil
}

// FeedSettings is a feed's canonical table, as a TOML document.
type FeedSettings struct {
	ID       string
	Settings string
}

// ManagementChanges is an edit made in the admin interface.
type ManagementChanges struct {
	Upsert []FeedSettings
	Remove []string
	// Settings, when set, replaces the global management settings.
	Settings *string
}

// Empty reports whether the changes write nothing.
func (c ManagementChanges) Empty() bool {
	return len(c.Upsert) == 0 && len(c.Remove) == 0 && c.Settings == nil
}

// SaveManagement writes an edit in one transaction. Updated feeds and settings get a new revision;
// their import records stay as they were, so a later export knows they changed.
func (s *Store) SaveManagement(ctx context.Context, changes ManagementChanges) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin save")
	}
	defer func() { _ = tx.Rollback() }()

	now := s.timestamp()
	for _, f := range changes.Upsert {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO feeds (id, settings, revision, updated_at) VALUES (?, ?, 1, ?)
			ON CONFLICT (id) DO UPDATE SET settings = excluded.settings, revision = revision + 1, updated_at = excluded.updated_at`,
			f.ID, f.Settings, now); err != nil {
			return errors.Wrapf(err, "save feed %s", f.ID)
		}
	}
	for _, id := range changes.Remove {
		if _, err := tx.ExecContext(ctx, `DELETE FROM feeds WHERE id = ?`, id); err != nil {
			return errors.Wrapf(err, "remove feed %s", id)
		}
	}
	if changes.Settings != nil {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO management_settings (id, settings, imported, revision, updated_at) VALUES (1, ?, '', 1, ?)
			ON CONFLICT (id) DO UPDATE SET settings = excluded.settings, revision = revision + 1, updated_at = excluded.updated_at`,
			*changes.Settings, now); err != nil {
			return errors.Wrap(err, "save management settings")
		}
	}
	return errors.Wrap(tx.Commit(), "commit save")
}
