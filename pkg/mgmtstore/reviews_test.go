package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/override"
)

func TestReviewFieldsAreIndependentAndRevisionChecked(t *testing.T) {
	ctx := context.Background()
	s, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer s.Close()
	require.NoError(t, s.SaveManagement(ctx, ManagementChanges{Upsert: []FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	require.NoError(t, s.SetReviewEnabled(ctx, "show", true))
	target := override.Target{FeedID: "show", EpisodeID: "ep"}
	initial := []Review{
		{Target: target, Field: override.FieldTitle, SourceValue: "Source title", CandidateValue: "RSS title"},
		{Target: target, Field: override.FieldDescription, SourceValue: "Source description", CandidateValue: "RSS description"},
	}
	require.NoError(t, s.SaveReviewCandidates(ctx, "show", []string{"ep"}, initial))
	require.NoError(t, s.DecideReview(ctx, target, override.FieldTitle, 1, "approved", "editor"))
	items, err := s.Reviews(ctx, "show")
	require.NoError(t, err)
	require.Len(t, items, 2)
	statuses := map[override.Field]string{}
	for _, item := range items {
		statuses[item.Field] = item.Status
	}
	assert.Equal(t, "approved", statuses[override.FieldTitle])
	assert.Equal(t, "pending", statuses[override.FieldDescription])
	value, ok, err := s.GetOverride(ctx, target, override.FieldTitle)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "RSS title", value.Value)
	require.ErrorIs(t, s.DecideReview(ctx, target, override.FieldTitle, 1, "rejected", "editor"), ErrReviewConflict)
	queue, err := s.Reviews(ctx, "")
	require.NoError(t, err)
	require.Len(t, queue, 1)
	assert.Equal(t, override.FieldDescription, queue[0].Field)

	// The same RSS value keeps a decision; a changed value asks again and drops the stale override.
	require.NoError(t, s.SaveReviewCandidates(ctx, "show", []string{"ep"}, initial))
	items, err = s.Reviews(ctx, "show")
	require.NoError(t, err)
	for _, item := range items {
		if item.Field == override.FieldTitle {
			assert.Equal(t, "approved", item.Status)
		}
	}
	initial[0].CandidateValue = "New RSS title"
	require.NoError(t, s.SaveReviewCandidates(ctx, "show", []string{"ep"}, initial))
	value, ok, err = s.GetOverride(ctx, target, override.FieldTitle)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Empty(t, value)
	queue, err = s.Reviews(ctx, "")
	require.NoError(t, err)
	require.Len(t, queue, 2)
	require.NoError(t, s.SaveReviewCandidates(ctx, "show", []string{"ep"}, nil))
	queue, err = s.Reviews(ctx, "")
	require.NoError(t, err)
	assert.Empty(t, queue, "a matched episode with no remaining difference has no pending fields")

	require.NoError(t, s.SetReviewEnabled(ctx, "show", false))
	queue, err = s.Reviews(ctx, "")
	require.NoError(t, err)
	assert.Empty(t, queue)
	_, err = s.SetOverride(ctx, target, "title", "Manual title", "editor")
	require.NoError(t, err)
	require.NoError(t, s.SetReviewEnabled(ctx, "show", true))
	require.NoError(t, s.SetReviewEnabled(ctx, "show", false))
	value, ok, err = s.GetOverride(ctx, target, override.FieldTitle)
	require.NoError(t, err)
	assert.True(t, ok, "switching review off must not delete unrelated manual edits")
	assert.Equal(t, "Manual title", value.Value)
}
