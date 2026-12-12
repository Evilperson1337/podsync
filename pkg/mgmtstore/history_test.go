package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestHistorySurvivesRestartAndPrunesAtBoundary(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	clock := base.Add(-90 * 24 * time.Hour)
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	days, err := store.HistoryRetentionDays(ctx)
	require.NoError(t, err)
	require.Equal(t, 90, days)

	event := ExecutionEvent{ExecutionID: "run-1", FeedID: "feed", Event: "started"}
	decision := EpisodeDecision{ExecutionID: "run-1", FeedID: "feed", EpisodeID: "ep", ReasonCode: "filtered", Reason: "excluded by title", Source: "configuration"}
	require.NoError(t, store.AppendExecutionEvent(ctx, event))
	require.NoError(t, store.AppendEpisodeDecision(ctx, decision))
	clock = clock.Add(time.Nanosecond)
	require.NoError(t, store.AppendExecutionEvent(ctx, ExecutionEvent{ExecutionID: "run-1", FeedID: "feed", Event: "succeeded"}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, decision))
	require.NoError(t, store.Close())

	clock = base
	store, _, err = openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	defer store.Close()
	events, err := store.ExecutionHistory(ctx, "run-1")
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.Equal(t, "started", events[0].Event)
	require.Equal(t, "succeeded", events[1].Event)
	decisions, err := store.EpisodeDecisions(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Len(t, decisions, 2)
	require.NoError(t, store.PruneHistory(ctx))
	events, err = store.ExecutionHistory(ctx, "run-1")
	require.NoError(t, err)
	require.Len(t, events, 2, "the exact boundary is retained")
	decisions, err = store.EpisodeDecisions(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Len(t, decisions, 2)

	clock = base.Add(time.Nanosecond)
	require.NoError(t, store.PruneHistory(ctx))
	events, err = store.ExecutionHistory(ctx, "run-1")
	require.NoError(t, err)
	require.Len(t, events, 1)
	decisions, err = store.EpisodeDecisions(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Len(t, decisions, 1)

	require.NoError(t, store.SetHistoryRetentionDays(ctx, 1))
	require.NoError(t, store.PruneHistory(ctx))
	events, err = store.ExecutionHistory(ctx, "run-1")
	require.NoError(t, err)
	require.Empty(t, events)
	decisions, err = store.EpisodeDecisions(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Empty(t, decisions)
}
