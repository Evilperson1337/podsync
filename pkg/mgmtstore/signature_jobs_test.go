package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFinishedSignatureJobSurvivesRestartAndSharesHistoryRetention(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	clock := base.Add(-90 * 24 * time.Hour)
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	job := FinishedSignatureJob{ID: "job-1", FeedID: "show", FinishedAt: clock, Payload: []byte(`{"id":"job-1","state":"done"}`)}
	require.NoError(t, store.SaveFinishedSignatureJob(ctx, job))
	job.ID, job.FinishedAt = "job-2", clock.Add(time.Nanosecond)
	require.NoError(t, store.SaveFinishedSignatureJob(ctx, job))
	require.NoError(t, store.Close())

	clock = base
	store, _, err = openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	defer store.Close()
	items, err := store.FinishedSignatureJobs(ctx, "show")
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "job-2", items[0].ID)
	require.NoError(t, store.PruneHistory(ctx))
	items, err = store.FinishedSignatureJobs(ctx, "show")
	require.NoError(t, err)
	require.Len(t, items, 2, "the exact boundary is retained")
	clock = base.Add(time.Nanosecond)
	require.NoError(t, store.PruneHistory(ctx))
	items, err = store.FinishedSignatureJobs(ctx, "show")
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "job-2", items[0].ID)
	_, ok, err := store.FinishedSignatureJob(ctx, "job-1")
	require.NoError(t, err)
	require.False(t, ok)
}
