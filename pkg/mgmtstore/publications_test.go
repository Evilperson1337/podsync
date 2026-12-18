package mgmtstore

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublicationSnapshotsSurviveRestartAndExpireAtRetentionBoundary(t *testing.T) {
	ctx := t.Context()
	base := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	clock := base.Add(-90*24*time.Hour - time.Nanosecond)
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	old, err := store.BeginPublication(ctx, "show", "rss", "<rss>old</rss>")
	require.NoError(t, err)
	require.NoError(t, store.FinishPublication(ctx, old, true))
	clock = clock.Add(time.Nanosecond)
	boundary, err := store.BeginPublication(ctx, "show", "rss", "<rss>boundary</rss>")
	require.NoError(t, err)
	require.NoError(t, store.FinishPublication(ctx, boundary, true))
	clock = base
	unknown, err := store.BeginPublication(ctx, "show", "rss", "<rss>unknown</rss>")
	require.NoError(t, err)
	require.NoError(t, store.Close())
	store, _, err = openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	defer store.Close()
	snapshot, err := store.PublicationSnapshot(ctx, boundary)
	require.NoError(t, err)
	assert.Equal(t, "<rss>boundary</rss>", snapshot.Content)
	assert.Equal(t, "published", snapshot.State)
	snapshot, err = store.PublicationSnapshot(ctx, unknown)
	require.NoError(t, err)
	assert.Equal(t, "staged", snapshot.State)
	require.NoError(t, store.PruneHistory(ctx))
	_, err = store.PublicationSnapshot(ctx, old)
	require.ErrorIs(t, err, ErrPublicationNotFound)
	_, err = store.PublicationSnapshot(ctx, boundary)
	require.NoError(t, err)
	items, err := store.PublicationSnapshots(ctx, "show", "rss")
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Empty(t, items[0].Content)
}
