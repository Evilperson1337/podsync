package mgmtstore

import "context"

// MigrationObjects lists objects this migration claimed before writing, including interrupted
// writes. Ownership allows a resume to repair an incomplete or corrupt destination object.
func (s *Store) MigrationObjects(ctx context.Context, id string) (map[string]string, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT name, sha256 FROM storage_migration_objects WHERE migration_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	objects := map[string]string{}
	for rows.Next() {
		var name, checksum string
		if err := rows.Scan(&name, &checksum); err != nil {
			return nil, err
		}
		objects[name] = checksum
	}
	return objects, rows.Err()
}

// StageMigrationObject records expected bytes durably before the first destination write.
func (s *Store) StageMigrationObject(ctx context.Context, id, name, checksum string, size int64) error {
	if id == "" || name == "" || len(checksum) != 64 || size < 0 {
		return ErrInvalidHistory
	}
	_, err := s.db().ExecContext(ctx, `INSERT INTO storage_migration_objects (migration_id, name, sha256, size, verified, updated_at) VALUES (?, ?, ?, ?, 0, ?) ON CONFLICT (migration_id, name) DO UPDATE SET sha256 = excluded.sha256, size = excluded.size, verified = 0, updated_at = excluded.updated_at`, id, name, checksum, size, s.now().UTC().UnixNano())
	return err
}

// VerifyMigrationObject records that a full authenticated destination read matched the source.
func (s *Store) VerifyMigrationObject(ctx context.Context, id, name string) error {
	_, err := s.db().ExecContext(ctx, `UPDATE storage_migration_objects SET verified = 1, updated_at = ? WHERE migration_id = ? AND name = ?`, s.now().UTC().UnixNano(), id, name)
	return err
}
