package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
)

func ledgerFixture(t *testing.T) recoveryFixture {
	t.Helper()
	f := newRecoveryFixture(t)
	require.NoError(t, f.history.SaveManagement(t.Context(), mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	f.manager.SetEpisodePolicies(f.history)
	return f
}

func TestProtectedEpisodeSurvivesCleanupUntilUnprotected(t *testing.T) {
	f := ledgerFixture(t)
	ctx := context.Background()
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	result, err := f.manager.ChangeLedgerEpisode(ctx, "show", "good-1", "protect", "admin", 0)
	require.NoError(t, err)
	require.True(t, result.Protected)
	require.NoError(t, f.manager.cleanup(ctx, f.config))
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err)
	result, err = f.manager.ChangeLedgerEpisode(ctx, "show", "good-1", "unprotect", "admin", result.Revision)
	require.NoError(t, err)
	require.False(t, result.Protected)
	require.NoError(t, f.manager.cleanup(ctx, f.config))
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.True(t, os.IsNotExist(err))
	episode, err := f.manager.db.GetEpisode(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeCleaned, episode.Status)
}

func TestUnpublishSurvivesSyncAndCleanupAndUndoRetainsHistory(t *testing.T) {
	f := ledgerFixture(t)
	ctx := context.Background()
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	result, err := f.manager.ChangeLedgerEpisode(ctx, "show", "good-1", "unpublish", "admin", 0)
	require.NoError(t, err)
	assert.True(t, result.Published)
	assert.True(t, result.Unpublished)
	readXML := func() string {
		data, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show.xml"))
		require.NoError(t, err)
		return string(data)
	}
	assert.NotContains(t, readXML(), "good-1.mp3")
	assert.Contains(t, readXML(), "good-2.mp3")
	require.NoError(t, f.manager.syncEpisodeMetadata("show", []*model.Episode{{ID: "good-1", Title: "Synced again"}}))
	require.NoError(t, f.manager.cleanup(ctx, f.config))
	require.NoError(t, f.manager.buildXML(ctx, f.config))
	assert.NotContains(t, readXML(), "good-1.mp3")
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err, "unpublished media remains available for undo")
	result, err = f.manager.ChangeLedgerEpisode(ctx, "show", "good-1", "undo_unpublish", "admin", result.Revision)
	require.NoError(t, err)
	assert.False(t, result.Unpublished)
	assert.Contains(t, readXML(), "good-1.mp3")
	assert.Contains(t, readXML(), "Synced again")
	history, err := f.history.EpisodeDecisions(ctx, "show", "good-1")
	require.NoError(t, err)
	require.Len(t, history, 2)
	assert.Equal(t, "manual_undo_unpublish", history[0].ReasonCode)
	assert.Equal(t, "manual_unpublish", history[1].ReasonCode)
	items, err := f.manager.EpisodeLedger(ctx, "show")
	require.NoError(t, err)
	require.Len(t, items, 3, "failures remain in the inventory")
}

func TestCleanupDoesNotRemoveMediaWhenProtectionCannotBeRead(t *testing.T) {
	f := ledgerFixture(t)
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	require.NoError(t, f.history.Close())
	require.Error(t, f.manager.cleanup(t.Context(), f.config))
	_, err := os.Stat(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err)
}

type ledgerPublicationFailure struct{ fs.Storage }

func (ledgerPublicationFailure) BeginPublish(context.Context, string) (fs.PublishSession, error) {
	return nil, errors.New("storage unavailable")
}

func TestLedgerReportsSavedPolicyWhenPublicationFails(t *testing.T) {
	f := ledgerFixture(t)
	f.manager.publicationService().publisher = fs.NewPublisher(ledgerPublicationFailure{f.storage})
	result, err := f.manager.ChangeLedgerEpisode(t.Context(), "show", "good-1", "unpublish", "admin", 0)
	require.NoError(t, err)
	assert.True(t, result.Unpublished)
	assert.False(t, result.Published)
	assert.Contains(t, result.Warning, "choice was saved")
	policies, err := f.history.EpisodePolicies(t.Context(), "show")
	require.NoError(t, err)
	assert.True(t, policies["good-1"].Unpublished)
}
