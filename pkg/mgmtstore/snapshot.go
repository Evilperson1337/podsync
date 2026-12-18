package mgmtstore

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// Snapshot creates a consistent standalone database, including import records and WAL contents.
// The caller supplies a new path inside a private directory; existing files are never replaced.
func (s *Store) Snapshot(ctx context.Context, target string) error {
	if _, err := s.db().ExecContext(ctx, `VACUUM INTO ?`, target); err != nil {
		return err
	}
	if err := restrictFile(target); err != nil {
		_ = os.Remove(target)
		return err
	}
	return nil
}

// ValidateSnapshot reads an isolated snapshot without migrating or changing it. A version header
// alone is insufficient: the schema must match the migrations at that version exactly.
func ValidateSnapshot(ctx context.Context, path string) (int, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	uri := &url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro&immutable=1"}
	database, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return 0, err
	}
	defer database.Close()
	database.SetMaxOpenConns(1)
	version, err := checkSQLite(ctx, database, "snapshot")
	if err != nil {
		return 0, err
	}
	migrations, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	if version > len(migrations) {
		return 0, ErrSchemaNewer
	}
	if version < 1 {
		return 0, fmt.Errorf("snapshot has no supported management schema")
	}
	if err := checkSchema(ctx, database, version, "snapshot"); err != nil {
		return 0, err
	}
	return version, nil
}

// Validate checks the open management database after a restore cutover: SQLite integrity and
// foreign keys, the exact current schema, and the core reads the running service depends on.
func (s *Store) Validate(ctx context.Context) error {
	version, err := checkSQLite(ctx, s.db(), "management store")
	if err != nil {
		return err
	}
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	if version != len(migrations) {
		return fmt.Errorf("management store schema version %d does not match %d", version, len(migrations))
	}
	if err := checkSchema(ctx, s.db(), version, "management store"); err != nil {
		return err
	}
	if _, err := s.Feeds(ctx); err != nil {
		return fmt.Errorf("read feeds: %w", err)
	}
	if _, err := s.FeedLifecycles(ctx); err != nil {
		return fmt.Errorf("read feed lifecycles: %w", err)
	}
	if _, _, err := s.Settings(ctx); err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	return nil
}

func checkSQLite(ctx context.Context, database *sql.DB, what string) (int, error) {
	var check string
	if err := database.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&check); err != nil {
		return 0, err
	}
	if check != "ok" {
		return 0, fmt.Errorf("%s integrity check failed", what)
	}
	var version int
	if err := database.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return 0, err
	}
	rows, err := database.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return 0, err
	}
	invalid := rows.Next()
	rowErr := rows.Err()
	rows.Close()
	if rowErr != nil {
		return 0, rowErr
	}
	if invalid {
		return 0, fmt.Errorf("%s foreign key check failed", what)
	}
	return version, nil
}

func checkSchema(ctx context.Context, database *sql.DB, version int, what string) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	expected, err := openDB(":memory:", nil)
	if err != nil {
		return err
	}
	defer expected.Close()
	for _, migration := range migrations[:version] {
		if err := expected.apply(ctx, migration); err != nil {
			return err
		}
	}
	actualSchema, err := snapshotSchema(ctx, database)
	if err != nil {
		return err
	}
	expectedSchema, err := snapshotSchema(ctx, expected.db())
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actualSchema, expectedSchema) {
		return fmt.Errorf("%s schema does not match its version", what)
	}
	return nil
}

func snapshotSchema(ctx context.Context, database *sql.DB) ([]string, error) {
	rows, err := database.QueryContext(ctx, `SELECT type, name, COALESCE(sql, '') FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY type, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var schema []string
	for rows.Next() {
		var kind, name, definition string
		if err := rows.Scan(&kind, &name, &definition); err != nil {
			return nil, err
		}
		schema = append(schema, kind+"|"+name+"|"+strings.Join(strings.Fields(definition), " "))
	}
	return schema, rows.Err()
}
