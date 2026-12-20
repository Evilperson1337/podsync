package update

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
)

func TestUpdateAndEpisodeDecisionShareDurableExecutionID(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer store.Close()
	config := &feed.Config{ID: "show", URL: "https://youtube.com/channel/show", Format: model.FormatAudio, PageSize: 10}
	manager := &Manager{
		hostname: "https://podsync.test", db: newTestDB(t), fs: newTestLocalStorage(t), history: store,
		feeds: map[string]*feed.Config{"show": config},
		buildFeed: func(context.Context, *feed.Config) (*model.Feed, error) {
			return &model.Feed{ID: "show", Title: "Show", Episodes: []*model.Episode{{ID: "ep", Title: "Episode", VideoURL: "", Status: model.EpisodeNew}}}, nil
		},
	}
	_, err = manager.UpdateWithSummary(ctx, config)
	require.NoError(t, err)
	decisions, err := store.EpisodeDecisions(ctx, "show", "ep")
	require.NoError(t, err)
	require.Len(t, decisions, 1)
	assert.Equal(t, model.ReasonMissingMediaURL, decisions[0].ReasonCode)
	events, err := store.ExecutionHistory(ctx, decisions[0].ExecutionID)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "started", events[0].Event)
	assert.Equal(t, "succeeded", events[1].Event)
	assert.Equal(t, events[0].ExecutionID, events[1].ExecutionID)
}
