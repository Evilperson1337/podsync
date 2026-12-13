package update

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mxpv/podsync/pkg/feed"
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
