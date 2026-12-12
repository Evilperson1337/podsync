package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/override"
)

func TestOverridePersistsAndClearRevealsSyncedValue(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "management.db")
	s, _, err := Open(ctx, path)
	require.NoError(t, err)
	require.NoError(t, s.SaveManagement(ctx, ManagementChanges{Upsert: []FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	target := override.Target{FeedID: "show", EpisodeID: "episode"}
	set, err := s.SetOverride(ctx, target, "title", "Manual title", "editor")
	require.NoError(t, err)
	assert.Equal(t, "editor", set.Source)
	assert.False(t, set.SetAt.IsZero())
	require.NoError(t, s.Close())

	s, _, err = Open(ctx, path)
	require.NoError(t, err)
	defer s.Close()
	items, err := s.ListOverrides(ctx, "show")
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, set, items[0])
	require.NoError(t, s.ClearOverride(ctx, target, override.FieldTitle))
	items, err = s.ListOverrides(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, items)
	_, err = s.SetOverride(ctx, target, "title", "Manual again", "editor")
	require.NoError(t, err)
	require.NoError(t, s.SaveManagement(ctx, ManagementChanges{Remove: []string{"show"}}))
	items, err = s.ListOverrides(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, items, "removing a feed must remove its overrides")
}

func TestOverrideRejectsInvalidFieldAndValue(t *testing.T) {
	s, _, err := Open(context.Background(), filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer s.Close()
	require.NoError(t, s.SaveManagement(context.Background(), ManagementChanges{Upsert: []FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	_, err = s.SetOverride(context.Background(), override.Target{FeedID: "show"}, "order", "2", "editor")
	require.ErrorIs(t, err, override.ErrInvalid)
	_, err = s.SetOverride(context.Background(), override.Target{FeedID: "show"}, "artwork", "javascript:bad", "editor")
	require.ErrorIs(t, err, override.ErrInvalid)
}
