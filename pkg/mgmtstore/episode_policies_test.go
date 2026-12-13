package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEpisodePolicyAndHistoryPersistTogether(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := Open(ctx, path)
	require.NoError(t, err)
	require.NoError(t, store.SaveManagement(ctx, ManagementChanges{Upsert: []FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	policy, err := store.ChangeEpisodePolicy(ctx, "show", "ep", "protect", "admin", 0)
	require.NoError(t, err)
	assert.Equal(t, EpisodePolicy{Protected: true, Revision: 1}, policy)
	_, err = store.ChangeEpisodePolicy(ctx, "show", "ep", "unpublish", "admin", 0)
	require.ErrorIs(t, err, ErrEpisodePolicyConflict)
	policy, err = store.ChangeEpisodePolicy(ctx, "show", "ep", "unpublish", "admin", 1)
	require.NoError(t, err)
	assert.Equal(t, EpisodePolicy{Protected: true, Unpublished: true, Revision: 2}, policy)
	require.NoError(t, store.Close())

	store, _, err = Open(ctx, path)
	require.NoError(t, err)
	defer store.Close()
	policies, err := store.EpisodePolicies(ctx, "show")
	require.NoError(t, err)
	assert.Equal(t, policy, policies["ep"])
	history, err := store.EpisodeDecisions(ctx, "show", "ep")
	require.NoError(t, err)
	require.Len(t, history, 2, "the stale write made no decision")
	assert.Equal(t, "manual_unpublish", history[0].ReasonCode)
	assert.Equal(t, "admin", history[0].Source)
	_, err = store.ChangeEpisodePolicy(ctx, "show", "ep", "invalid", "admin", 2)
	require.ErrorIs(t, err, ErrInvalidHistory)
	policies, err = store.EpisodePolicies(ctx, "show")
	require.NoError(t, err)
	assert.Equal(t, policy, policies["ep"])
}
