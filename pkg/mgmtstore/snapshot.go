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
	return os.Chmod(target, 0600)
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
	var check string
	if err := database.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&check); err != nil {
		return 0, err
	}
	if check != "ok" {
		return 0, fmt.Errorf("snapshot integrity check failed")
	}
	var version int
	if err := database.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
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
		return 0, fmt.Errorf("snapshot foreign key check failed")
	}
	expected, err := openDB(":memory:", nil)
	if err != nil {
		return 0, err
	}
	defer expected.Close()
	for _, migration := range migrations[:version] {
		if err := expected.apply(ctx, migration); err != nil {
			return 0, err
		}
	}
	actualSchema, err := snapshotSchema(ctx, database)
	if err != nil {
		return 0, err
	}
	expectedSchema, err := snapshotSchema(ctx, expected.db())
	if err != nil {
		return 0, err
	}
	if !reflect.DeepEqual(actualSchema, expectedSchema) {
		return 0, fmt.Errorf("snapshot schema does not match its version")
	}
	return version, nil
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
