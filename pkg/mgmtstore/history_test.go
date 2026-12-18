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

func TestEpisodeExecutionEventsListsOnlyRunsThatTouchedTheEpisode(t *testing.T) {
	ctx := context.Background()
	store, _, err := openWith(ctx, filepath.Join(t.TempDir(), "management.db"), time.Now)
	require.NoError(t, err)
	defer store.Close()

	events, err := store.EpisodeExecutionEvents(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Empty(t, events, "an episode with no decisions has no runs")

	for _, run := range []string{"run-1", "run-2", "run-3"} {
		require.NoError(t, store.AppendExecutionEvent(ctx, ExecutionEvent{ExecutionID: run, FeedID: "feed", Event: "started"}))
	}
	require.NoError(t, store.AppendEpisodeDecision(ctx, EpisodeDecision{ExecutionID: "run-1", FeedID: "feed", EpisodeID: "ep", ReasonCode: "downloading", Source: "automatic_detection"}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, EpisodeDecision{ExecutionID: "run-1", FeedID: "feed", EpisodeID: "ep", ReasonCode: "download_failed", Source: "error"}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, EpisodeDecision{ExecutionID: "run-2", FeedID: "feed", EpisodeID: "other", ReasonCode: "downloaded", Source: "automatic_detection"}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, EpisodeDecision{ExecutionID: "run-3", FeedID: "other-feed", EpisodeID: "ep", ReasonCode: "downloaded", Source: "automatic_detection"}))
	require.NoError(t, store.AppendExecutionEvent(ctx, ExecutionEvent{ExecutionID: "run-1", FeedID: "feed", Event: "failed", Detail: "feed update failed"}))
	require.NoError(t, store.AppendExecutionEvent(ctx, ExecutionEvent{ExecutionID: "run-2", FeedID: "feed", Event: "succeeded"}))

	events, err = store.EpisodeExecutionEvents(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Len(t, events, 2, "one run touched the episode, counted once despite two decisions")
	require.Equal(t, "run-1", events[0].ExecutionID)
	require.Equal(t, "started", events[0].Event)
	require.Equal(t, "failed", events[1].Event)
	require.Equal(t, "feed update failed", events[1].Detail)
}

func TestExecutionEvidenceSurvivesRestartAndPrunesAtBoundary(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	clock := base.Add(-90 * 24 * time.Hour)
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	evidence := func(payload string) ExecutionEvidence {
		return ExecutionEvidence{ExecutionID: "run-1", FeedID: "feed", EpisodeID: "ep", Kind: "download", Outcome: "failed", Payload: []byte(payload)}
	}
	require.NoError(t, store.AppendExecutionEvidence(ctx, evidence(`{"at":"boundary"}`)))
	clock = clock.Add(time.Nanosecond)
	require.NoError(t, store.AppendExecutionEvidence(ctx, evidence(`{"at":"newer"}`)))
	require.NoError(t, store.Close())

	clock = base
	store, _, err = openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	defer store.Close()
	items, err := store.EpisodeEvidence(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, `{"at":"boundary"}`, string(items[0].Payload))
	byExecution, err := store.ExecutionEvidence(ctx, "run-1")
	require.NoError(t, err)
	require.Len(t, byExecution, 2)

	require.NoError(t, store.PruneHistory(ctx))
	items, err = store.EpisodeEvidence(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Len(t, items, 2, "the exact boundary is retained")

	clock = base.Add(time.Nanosecond)
	require.NoError(t, store.PruneHistory(ctx))
	items, err = store.EpisodeEvidence(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, `{"at":"newer"}`, string(items[0].Payload))

	require.NoError(t, store.SetHistoryRetentionDays(ctx, 1))
	clock = base.Add(48 * time.Hour)
	require.NoError(t, store.PruneHistory(ctx))
	items, err = store.EpisodeEvidence(ctx, "feed", "ep")
	require.NoError(t, err)
	require.Empty(t, items)
}
