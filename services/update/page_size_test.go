package update

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
)

func TestPageSizeExclusionPersistsReasonAndIsEligibleNextRun(t *testing.T) {
	ctx, _ := withExecutionID(context.Background(), "show")
	database := newTestDB(t)
	history, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer history.Close()
	require.NoError(t, database.AddFeed(ctx, "show", &model.Feed{ID: "show", Episodes: []*model.Episode{
		{ID: "one", Title: "One", Status: model.EpisodeNew, VideoURL: "https://example.com/one"},
		{ID: "two", Title: "Two", Status: model.EpisodeNew, VideoURL: "https://example.com/two"},
	}}))
	storage := newTestLocalStorage(t)
	manager := &Manager{db: database, fs: storage, history: history}
	config := &feed.Config{ID: "show", PageSize: 1, Format: model.FormatAudio}
	selected, err := manager.fetchEpisodes(ctx, config, false)
	require.NoError(t, err)
	require.Len(t, selected, 1)
	deferredID := "one"
	if selected[0].ID == deferredID {
		deferredID = "two"
	}
	episode, err := database.GetEpisode(ctx, "show", deferredID)
	require.NoError(t, err)
	assert.Equal(t, model.ReasonPageSizeLimit, episode.ReasonCode)
	assert.Equal(t, model.EpisodeNew, episode.Status)
	decisions, err := history.EpisodeDecisions(ctx, "show", deferredID)
	require.NoError(t, err)
	require.Len(t, decisions, 1)
	assert.Equal(t, model.ReasonPageSizeLimit, decisions[0].ReasonCode)
	assert.Equal(t, executionIDFromContext(ctx), decisions[0].ExecutionID)
	_, err = storage.Create(ctx, "show/"+selected[0].ID+".mp3", strings.NewReader("downloaded-media"))
	require.NoError(t, err)
	require.NoError(t, database.UpdateEpisode("show", selected[0].ID, func(e *model.Episode) error {
		e.Status = model.EpisodePublished
		return nil
	}))

	selected, err = manager.fetchEpisodes(ctx, config, false)
	require.NoError(t, err)
	require.Len(t, selected, 1)
	assert.Equal(t, deferredID, selected[0].ID, "the limit postpones rather than permanently excludes an episode")
}
