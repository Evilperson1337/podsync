package mgmtstore

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/pkg/errors"
)

// ErrAlreadyImported means the configuration file was imported before. The first import happens
// once; after that, changes from the file come in through a previewed re-import.
var ErrAlreadyImported = errors.New("the configuration file has already been imported; use a re-import")

// ErrRevisionConflict means a feed changed after a re-import preview was taken. Take a new preview.
var ErrRevisionConflict = errors.New("a feed changed since the preview was taken")

// FeedRecord is a feed as the store holds it now.
type FeedRecord struct {
	ID        string
	Settings  string // canonical feed table, as a TOML document
	Revision  int64
	RetiredAt string // empty while the feed is active
}

// ImportedFeed is one feed read from the configuration file.
type ImportedFeed struct {
	ID       string
	Settings string   // canonical feed table, as a TOML document
	Raw      string   // the feed table as written, aliases included, as a TOML document
	Present  []string // key paths present in the file
}

// ImportRecord is what the configuration file said when a feed was last imported.
type ImportRecord struct {
	ImportedFeed
	Revision int64 // the feed revision this import produced
}

// ReimportChanges is a reviewed re-import: what to write, and the revisions the preview saw.
// Remove is filled only after the typed confirmation of the shared safeguard (cmd/podsync).
type ReimportChanges struct {
	Upsert []ImportedFeed
	// Remove lists feeds the file no longer has, to delete with everything that cascades from
	// them: import record, metadata overrides and reviews, episode ledger and profile link.
	Remove []string
	// Expected maps each existing feed in Upsert and every feed in Remove to the revision the
	// preview saw.
	Expected map[string]int64
	// Settings, when set, replaces the global management settings, which must still be at
	// ExpectedSettings.
	Settings         *string
	ExpectedSettings int64
}

// Imported reports whether the configuration file has been imported.
func (s *Store) Imported(ctx context.Context) (bool, error) {
	var runs int
	if err := s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM import_runs`).Scan(&runs); err != nil {
		return false, errors.Wrap(err, "check earlier imports")
	}
	return runs > 0, nil
}

// Import writes the first import: the feeds and the global management settings, a TOML document.
// It is refused if any import has run before.
func (s *Store) Import(ctx context.Context, source string, feeds []ImportedFeed, settings string) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin import")
	}
	defer func() { _ = tx.Rollback() }()

	var runs int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM import_runs`).Scan(&runs); err != nil {
		return errors.Wrap(err, "check earlier imports")
	}
	if runs > 0 {
		return ErrAlreadyImported
	}
	now := s.timestamp()
	for _, f := range feeds {
		if err := insertFeed(ctx, tx, f, now); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO management_settings (id, settings, imported, revision, updated_at) VALUES (1, ?, ?, 1, ?)`,
		settings, settings, now); err != nil {
		return errors.Wrap(err, "insert management settings")
	}
	if err := recordRun(ctx, tx, "import", source, len(feeds), now); err != nil {
		return err
	}
	return errors.Wrap(tx.Commit(), "commit import")
}

// Feeds lists every feed, ordered by ID.
func (s *Store) Feeds(ctx context.Context) ([]FeedRecord, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT id, settings, revision, retired_at FROM feeds ORDER BY id`)
	if err != nil {
		return nil, errors.Wrap(err, "list feeds")
	}
	defer func() { _ = rows.Close() }()
	var feeds []FeedRecord
	for rows.Next() {
		var f FeedRecord
		if err := rows.Scan(&f.ID, &f.Settings, &f.Revision, &f.RetiredAt); err != nil {
			return nil, errors.Wrap(err, "read feed")
		}
		feeds = append(feeds, f)
	}
	return feeds, errors.Wrap(rows.Err(), "list feeds")
}

// ImportRecords lists the import record of every feed, keyed by feed ID.
func (s *Store) ImportRecords(ctx context.Context) (map[string]ImportRecord, error) {
	rows, err := s.db().QueryContext(ctx,
		`SELECT r.feed_id, f.settings, r.raw, r.present, r.revision FROM feed_import_records r JOIN feeds f ON f.id = r.feed_id`)
	if err != nil {
		return nil, errors.Wrap(err, "list import records")
	}
	defer func() { _ = rows.Close() }()
	records := map[string]ImportRecord{}
	for rows.Next() {
		var (
			r       ImportRecord
			present string
		)
		if err := rows.Scan(&r.ID, &r.Settings, &r.Raw, &present, &r.Revision); err != nil {
			return nil, errors.Wrap(err, "read import record")
		}
		if err := json.Unmarshal([]byte(present), &r.Present); err != nil {
			return nil, errors.Wrapf(err, "read present keys of %s", r.ID)
		}
		records[r.ID] = r
	}
	return records, errors.Wrap(rows.Err(), "list import records")
}

// ApplyReimport writes a reviewed re-import. Every existing feed it touches, and the settings, must
// still be at the revision the preview saw; otherwise nothing is written and ErrRevisionConflict is
// returned.
func (s *Store) ApplyReimport(ctx context.Context, source string, changes ReimportChanges) error {
	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin re-import")
	}
	defer func() { _ = tx.Rollback() }()

	current := func(id string) (int64, bool, error) {
		var revision int64
		err := tx.QueryRowContext(ctx, `SELECT revision FROM feeds WHERE id = ?`, id).Scan(&revision)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return revision, err == nil, errors.Wrapf(err, "read revision of %s", id)
	}
	check := func(id string) (bool, error) {
		revision, exists, err := current(id)
		if err != nil {
			return false, err
		}
		expected, seen := changes.Expected[id]
		if exists != seen || (exists && revision != expected) {
			return false, errors.Wrapf(ErrRevisionConflict, "feed %s", id)
		}
		return exists, nil
	}

	now := s.timestamp()
	for _, f := range changes.Upsert {
		exists, err := check(f.ID)
		if err != nil {
			return err
		}
		if !exists {
			if err := insertFeed(ctx, tx, f, now); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE feeds SET settings = ?, revision = revision + 1, updated_at = ? WHERE id = ?`,
			f.Settings, now, f.ID); err != nil {
			return errors.Wrapf(err, "update feed %s", f.ID)
		}
		present, err := json.Marshal(f.Present)
		if err != nil {
			return errors.Wrapf(err, "encode present keys of %s", f.ID)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE feed_import_records SET raw = ?, present = ?, revision = (SELECT revision FROM feeds WHERE id = ?), imported_at = ? WHERE feed_id = ?`,
			f.Raw, string(present), f.ID, now, f.ID); err != nil {
			return errors.Wrapf(err, "update import record of %s", f.ID)
		}
	}
	for _, id := range changes.Remove {
		exists, err := check(id)
		if err != nil {
			return err
		}
		if !exists {
			return errors.Wrapf(ErrRevisionConflict, "feed %s", id)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM feeds WHERE id = ?`, id); err != nil {
			return errors.Wrapf(err, "remove feed %s", id)
		}
	}
	if changes.Settings != nil {
		result, err := tx.ExecContext(ctx,
			`UPDATE management_settings SET settings = ?, imported = ?, revision = revision + 1, updated_at = ? WHERE id = 1 AND revision = ?`,
			*changes.Settings, *changes.Settings, now, changes.ExpectedSettings)
		if err != nil {
			return errors.Wrap(err, "update management settings")
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Wrap(ErrRevisionConflict, "management settings")
		}
	}
	if err := recordRun(ctx, tx, "reimport", source, len(changes.Upsert), now); err != nil {
		return err
	}
	return errors.Wrap(tx.Commit(), "commit re-import")
}

func insertFeed(ctx context.Context, tx *sql.Tx, f ImportedFeed, now string) error {
	present, err := json.Marshal(f.Present)
	if err != nil {
		return errors.Wrapf(err, "encode present keys of %s", f.ID)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO feeds (id, settings, revision, updated_at) VALUES (?, ?, 1, ?)`,
		f.ID, f.Settings, now); err != nil {
		return errors.Wrapf(err, "insert feed %s", f.ID)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO feed_import_records (feed_id, raw, present, revision, imported_at) VALUES (?, ?, ?, 1, ?)`,
		f.ID, f.Raw, string(present), now); err != nil {
		return errors.Wrapf(err, "insert import record of %s", f.ID)
	}
	return nil
}

func recordRun(ctx context.Context, tx *sql.Tx, kind, source string, count int, now string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO import_runs (kind, source, feed_count, imported_at) VALUES (?, ?, ?, ?)`,
		kind, source, count, now)
	return errors.Wrap(err, "record import run")
}
