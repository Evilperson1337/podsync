package update

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

func TestReprocessPreviewListsEveryDownloadedEpisodeWithoutWriting(t *testing.T) {
	ctx := context.Background()
	database := newTestDB(t)
	config := &feed.Config{ID: "show", URL: "https://example.com/show"}
	require.NoError(t, database.AddFeed(ctx, "show", &model.Feed{ID: "show", Episodes: []*model.Episode{
		{ID: "b", Title: "Second", Status: model.EpisodePublished, Size: 20},
		{ID: "a", Title: "First", Status: model.EpisodeStored, Size: 10},
		{ID: "c", Title: "Not downloaded", Status: model.EpisodeNew},
	}}))
	u := &Manager{db: database, feeds: map[string]*feed.Config{"show": config}}
	preview, err := u.PreviewReprocess(ctx, "show", "")
	require.NoError(t, err)
	assert.Equal(t, "feed", preview.Scope)
	assert.Equal(t, []ReprocessEpisode{{ID: "a", Title: "First", CurrentSize: 10}, {ID: "b", Title: "Second", CurrentSize: 20}}, preview.Episodes)
	assert.NotEmpty(t, preview.Token)
	assert.NotEmpty(t, preview.Warning)

	_, err = u.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobReprocessFeed, FeedID: "show"})
	var request *AudioRequestError
	require.ErrorAs(t, err, &request, "no job may run without the preview token")
	config.SignatureRules = []SignatureRule{{File: "new.wav", Action: "remove_segment"}}
	_, err = u.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobReprocessFeed, FeedID: "show", PreviewToken: preview.Token})
	require.ErrorIs(t, err, ErrReprocessPreviewStale)
	stored, err := database.GetEpisode(ctx, "show", "a")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeStored, stored.Status)
	assert.EqualValues(t, 10, stored.Size)
}
