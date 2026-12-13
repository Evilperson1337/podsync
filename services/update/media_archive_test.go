package update

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCleanupPreviewMatchesRetentionAndWritesNothing(t *testing.T) {
	f := ledgerFixture(t)
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	before, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err)
	plan, err := f.manager.ArchiveCleanupPreview(t.Context(), "show")
	require.NoError(t, err)
	require.Len(t, plan.Candidates, 1)
	assert.Equal(t, "good-1", plan.Candidates[0].EpisodeID)
	assert.Len(t, plan.Candidates[0].SHA256, 64)
	after, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err)
	assert.Equal(t, before, after)
	_, err = f.manager.ChangeLedgerEpisode(t.Context(), "show", "good-1", "protect", "admin", 0)
	require.NoError(t, err)
	plan, err = f.manager.ArchiveCleanupPreview(t.Context(), "show")
	require.NoError(t, err)
	assert.Empty(t, plan.Candidates)
	require.NoError(t, f.manager.cleanup(t.Context(), f.config))
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err)
}

func TestArchiveCleanupDeletesOnlyTheAcceptedPlan(t *testing.T) {
	f := ledgerFixture(t)
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	media := filepath.Join(f.storage.RootDir(), "show/good-1.mp3")

	refused := errors.New("not confirmed")
	var seen CleanupPreview
	_, err := f.manager.ArchiveCleanup(t.Context(), "show", func(plan CleanupPreview) error { seen = plan; return refused })
	require.ErrorIs(t, err, refused)
	require.Len(t, seen.Candidates, 1)
	_, err = os.Stat(media)
	require.NoError(t, err, "a refused plan deletes nothing")

	result, err := f.manager.ArchiveCleanup(t.Context(), "show", func(plan CleanupPreview) error {
		assert.Equal(t, seen, plan, "the plan carried out is the one shown")
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 1, result.Deleted)
	_, err = os.Stat(media)
	assert.True(t, os.IsNotExist(err), "the accepted candidate's media is deleted")
	episode, err := f.manager.db.GetEpisode(t.Context(), "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeCleaned, episode.Status)

	plan, err := f.manager.ArchiveCleanupPreview(t.Context(), "show")
	require.NoError(t, err)
	assert.Empty(t, plan.Candidates, "nothing is left to clean")
	result, err = f.manager.ArchiveCleanup(t.Context(), "show", func(CleanupPreview) error { return nil })
	require.NoError(t, err, "an empty plan runs and changes nothing")
	assert.Zero(t, result.Deleted)
	_, err = f.manager.ArchiveCleanup(t.Context(), "missing", func(CleanupPreview) error { return nil })
	assert.ErrorIs(t, err, model.ErrNotFound)
}
