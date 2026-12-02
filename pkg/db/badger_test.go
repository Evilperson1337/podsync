package db

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
)

var testCtx = context.TODO()

func TestNewBadger(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)

	err = db.Close()
	assert.NoError(t, err)
}

func TestBadger_Version(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	ver, err := db.Version()
	assert.NoError(t, err)
	assert.Equal(t, CurrentVersion, ver)
}

func TestBadger_AddFeed(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	err = db.AddFeed(testCtx, feed.ID, feed)
	assert.NoError(t, err)
}

func TestBadger_GetFeed(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	feed.Episodes = nil

	err = db.AddFeed(testCtx, feed.ID, feed)
	require.NoError(t, err)

	actual, err := db.GetFeed(testCtx, feed.ID)
	assert.NoError(t, err)
	assert.Equal(t, feed, actual)
}

func TestBadger_GetFeedNotFound(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	_, err = db.GetFeed(testCtx, "does-not-exist")
	assert.ErrorIs(t, err, model.ErrNotFound)
}

// TestBadger_AddFeedDoesNotOverwriteExistingEpisodes locks in the documented AddFeed contract
// (see the Storage interface): re-adding a feed must merge in new episodes without clobbering
// fields already recorded on existing ones, since the update pipeline calls AddFeed on every feed
// refresh to persist newly discovered episodes alongside ones already being downloaded/published.
func TestBadger_AddFeedDoesNotOverwriteExistingEpisodes(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	require.NoError(t, db.AddFeed(testCtx, feed.ID, feed))

	// Simulate progress recorded on episode 1 between two AddFeed calls (e.g. it was downloaded),
	// and a newly discovered episode 3 arriving on the second refresh.
	require.NoError(t, db.UpdateEpisode(feed.ID, "1", func(episode *model.Episode) error {
		episode.Status = model.EpisodeDownloaded
		episode.Size = 999
		return nil
	}))

	refreshed := getFeed()
	refreshed.Episodes = append(refreshed.Episodes, &model.Episode{ID: "3", Title: "Episode title 3", Order: "3"})
	require.NoError(t, db.AddFeed(testCtx, refreshed.ID, refreshed))

	episode1, err := db.GetEpisode(testCtx, feed.ID, "1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeDownloaded, episode1.Status, "progress recorded before the refresh must survive it")
	assert.EqualValues(t, 999, episode1.Size)

	episode3, err := db.GetEpisode(testCtx, feed.ID, "3")
	require.NoError(t, err)
	assert.Equal(t, "Episode title 3", episode3.Title, "an episode newly seen on refresh must still be added")
}

func TestBadger_GetEpisodeNotFound(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	require.NoError(t, db.AddFeed(testCtx, feed.ID, feed))

	_, err = db.GetEpisode(testCtx, feed.ID, "does-not-exist")
	assert.ErrorIs(t, err, model.ErrNotFound)
}

func TestBadger_DeleteEpisode(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	require.NoError(t, db.AddFeed(testCtx, feed.ID, feed))

	require.NoError(t, db.DeleteEpisode(feed.ID, "1"))

	_, err = db.GetEpisode(testCtx, feed.ID, "1")
	assert.ErrorIs(t, err, model.ErrNotFound)

	// The sibling episode must be unaffected.
	remaining, err := db.GetEpisode(testCtx, feed.ID, "2")
	require.NoError(t, err)
	assert.Equal(t, "2", remaining.ID)
}

func TestBadger_HealthSummaryRoundTrip(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	_, err = db.GetHealthSummary(testCtx)
	assert.ErrorIs(t, err, model.ErrNotFound, "no summary has been computed yet")

	summary := &model.HealthSummary{Status: "unhealthy", FailedEpisodes: 3, ComputedAt: time.Now().UTC()}
	require.NoError(t, db.SetHealthSummary(testCtx, summary))

	actual, err := db.GetHealthSummary(testCtx)
	require.NoError(t, err)
	assert.Equal(t, summary.Status, actual.Status)
	assert.Equal(t, summary.FailedEpisodes, actual.FailedEpisodes)

	// A later Set replaces the summary in place, it does not merge or accumulate.
	require.NoError(t, db.SetHealthSummary(testCtx, &model.HealthSummary{Status: "healthy"}))
	actual, err = db.GetHealthSummary(testCtx)
	require.NoError(t, err)
	assert.Equal(t, "healthy", actual.Status)
	assert.Zero(t, actual.FailedEpisodes)
}

func TestBadger_PublicationSummaryRoundTrip(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	_, err = db.GetPublicationSummary(testCtx)
	assert.ErrorIs(t, err, model.ErrNotFound)

	summary := &model.PublicationSummary{LastXMLFeedID: "feed-1", XMLBuildCount: 2}
	require.NoError(t, db.SetPublicationSummary(testCtx, summary))

	actual, err := db.GetPublicationSummary(testCtx)
	require.NoError(t, err)
	assert.Equal(t, "feed-1", actual.LastXMLFeedID)
	assert.Equal(t, 2, actual.XMLBuildCount)
}

func TestBadger_WalkFeeds(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	feed.Episodes = nil // These are not serialized to database

	err = db.AddFeed(testCtx, feed.ID, feed)
	assert.NoError(t, err)

	called := 0
	err = db.WalkFeeds(testCtx, func(actual *model.Feed) error {
		assert.EqualValues(t, feed, actual)
		called++
		return nil
	})

	assert.NoError(t, err)
	assert.Equal(t, called, 1)
}

func TestBadger_DeleteFeed(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	err = db.AddFeed(testCtx, feed.ID, feed)
	require.NoError(t, err)

	err = db.DeleteFeed(testCtx, feed.ID)
	assert.NoError(t, err)

	called := 0
	err = db.WalkFeeds(testCtx, func(feed *model.Feed) error {
		called++
		return nil
	})
	assert.NoError(t, err)
	assert.Equal(t, 0, called)
}

func TestBadger_UpdateEpisode(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	err = db.AddFeed(testCtx, feed.ID, feed)
	assert.NoError(t, err)

	err = db.UpdateEpisode(feed.ID, feed.Episodes[0].ID, func(file *model.Episode) error {
		file.Size = 333
		file.Status = model.EpisodeDownloaded
		return nil
	})
	assert.NoError(t, err)

	episode, err := db.GetEpisode(testCtx, feed.ID, feed.Episodes[0].ID)
	assert.NoError(t, err)

	assert.Equal(t, feed.Episodes[0].ID, episode.ID)
	assert.EqualValues(t, 333, episode.Size)
	assert.Equal(t, model.EpisodeDownloaded, episode.Status)

	assert.NoError(t, err)
}

func TestBadger_WalkEpisodes(t *testing.T) {
	dir := t.TempDir()

	db, err := NewBadger(&Config{Dir: dir})
	require.NoError(t, err)
	defer db.Close()

	feed := getFeed()
	err = db.AddFeed(testCtx, feed.ID, feed)
	assert.NoError(t, err)

	called := 0
	err = db.WalkEpisodes(testCtx, feed.ID, func(actual *model.Episode) error {
		assert.EqualValues(t, feed.Episodes[called], actual)
		called++
		return nil
	})

	assert.NoError(t, err)
	assert.Equal(t, called, 2)
}

func getFeed() *model.Feed {
	return &model.Feed{
		ID:             "1",
		ItemID:         "2",
		LinkType:       model.TypeChannel,
		Provider:       model.ProviderVimeo,
		CreatedAt:      time.Now().UTC(),
		LastAccess:     time.Now().UTC(),
		ExpirationTime: time.Now().UTC().Add(1 * time.Hour),
		Format:         "video",
		Quality:        "high",
		PageSize:       50,
		Title:          "Test",
		Description:    "Test",
		PubDate:        time.Now().UTC(),
		Author:         "",
		ItemURL:        "https://vimeo.com",
		Episodes: []*model.Episode{
			{
				ID:          "1",
				Title:       "Episode title 1",
				Description: "Episode description 1",
				Duration:    100,
				VideoURL:    "https://vimeo.com/123",
				PubDate:     time.Now().UTC(),
				Size:        1234,
				Order:       "1",
			},
			{
				ID:          "2",
				Title:       "Episode title 2",
				Description: "Episode description 2",
				Duration:    299,
				VideoURL:    "https://vimeo.com/321",
				PubDate:     time.Now().UTC(),
				Size:        4321,
				Order:       "2",
			},
		},
		UpdatedAt: time.Now().UTC(),
	}
}
