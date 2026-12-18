package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStoreValidateAcceptsAnOpenDatabaseAndRejectsSchemaDrift(t *testing.T) {
	ctx := context.Background()
	store, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.Import(ctx, "config.toml", []ImportedFeed{{ID: "show", Settings: `url = "https://example.com/show"`}}, "keep_last = 5\n"))
	require.NoError(t, store.Validate(ctx), "the current schema and core reads pass")

	_, err = store.db().ExecContext(ctx, `PRAGMA user_version = 1`)
	require.NoError(t, err)
	require.ErrorContains(t, store.Validate(ctx), "does not match")
}
