package admin

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// newEpisodeServer serves the feed "news.daily" with three episodes. With audio, the media of the
// episode "old" is on storage (fakeAudio); without it, the server has no media routes at all.
func newEpisodeServer(t *testing.T, audio bool) *Server {
	t.Helper()
	cfg := proxyConfig()
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	srv, database := newTestServer(t, cfg, fakeRuntime{feeds: []FeedRuntime{{Config: &feed.Config{ID: "news.daily", URL: "https://example.com/news", Format: model.FormatAudio}}}})
	if audio {
		srv.opts.Signatures = &fakeAudio{}
	}
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)

	day := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	require.NoError(t, database.AddFeed(t.Context(), "news.daily", &model.Feed{ID: "news.daily", Episodes: []*model.Episode{
		{
			ID: "old", Title: "Old", Description: "First line.\n\nSecond <b>line</b>.", Link: "https://www.youtube.com/watch?v=old",
			Status: model.EpisodePublished, PubDate: day.Add(-48 * time.Hour), Duration: 6120, Size: 52_000_000,
			ProcessedAt: day, MetadataSource: "provider",
			AudiobookshelfLink: &model.HardlinkRecord{Path: "/abs/News/old.mp3"},
		},
		{
			ID: "ep 1", Title: "Broken", Summary: "Only a summary.", Status: model.EpisodeError, PubDate: day,
			LastError: "GET https://api.example.com/v3/videos?id=1&key=SECRET-KEY failed: 403", LastErrorAt: day, RetryCount: 2,
			FailureCategory: "provider", ReasonCode: "download_failed",
			Diagnostics: map[string]string{"request": "https://api.example.com/x?key=SECRET-KEY"},
		},
		{ID: "mid", Title: "Middle", Status: model.EpisodeCleaned, PubDate: day.Add(-24 * time.Hour)},
	}}))
	return rebuilt
}

func getEpisode(t *testing.T, srv *Server, path string) (int, EpisodeDetails, string) {
	t.Helper()
	rec := serve(srv, editorRequest(http.MethodGet, path, "", false))
	var body EpisodeDetails
	if rec.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	}
	return rec.Code, body, rec.Body.String()
}

func TestEpisodeEndpoint(t *testing.T) {
	srv := newEpisodeServer(t, true)

	code, old, raw := getEpisode(t, srv, "/api/v1/feeds/news.daily/episodes/old")
	require.Equal(t, http.StatusOK, code, raw)
	assert.Equal(t, "Old", old.Title)
	assert.Equal(t, "First line.\n\nSecond <b>line</b>.", old.Description, "the description is sent as stored, for the page to show as text")
	assert.Equal(t, "https://www.youtube.com/watch?v=old", old.Link)
	assert.Equal(t, int64(6120), old.Duration)
	assert.Equal(t, int64(52_000_000), old.Size)
	assert.True(t, old.Downloaded)
	assert.True(t, old.MediaAvailable)
	assert.Equal(t, "old.mp3", old.Diagnostics.File)
	assert.Equal(t, "/abs/News/old.mp3", old.Diagnostics.Audiobookshelf)
	assert.Equal(t, "provider", old.Diagnostics.MetadataSource)
	require.NotNil(t, old.Diagnostics.ProcessedAt)
	assert.Nil(t, old.Diagnostics.LastErrorAt, "an unset time is left out")
	assert.Equal(t, &EpisodeRef{ID: "mid", Title: "Middle"}, old.Newer)
	assert.Nil(t, old.Older, "the oldest episode has nothing older")

	// An ID that needs encoding resolves.
	code, broken, raw := getEpisode(t, srv, "/api/v1/feeds/news.daily/episodes/ep%201")
	require.Equal(t, http.StatusOK, code, raw)
	assert.Equal(t, "Only a summary.", broken.Description, "the summary stands in for a missing description")
	assert.False(t, broken.Downloaded)
	assert.False(t, broken.MediaAvailable)
	assert.Equal(t, "download_failed", broken.ReasonCode)
	assert.Equal(t, 2, broken.Diagnostics.RetryCount)
	assert.Equal(t, "provider", broken.Diagnostics.FailureCategory)
	require.NotNil(t, broken.Diagnostics.LastErrorAt)
	assert.Nil(t, broken.Newer, "the newest episode has nothing newer")
	assert.Equal(t, &EpisodeRef{ID: "mid", Title: "Middle"}, broken.Older)
	assert.NotContains(t, raw, "SECRET-KEY", "URL queries are removed from failure text")
	assert.Contains(t, broken.Diagnostics.LastError, "https://api.example.com/v3/videos?…")
	assert.Equal(t, "https://api.example.com/x?…", broken.Diagnostics.Details["request"])

	code, cleaned, raw := getEpisode(t, srv, "/api/v1/feeds/news.daily/episodes/mid")
	require.Equal(t, http.StatusOK, code, raw)
	assert.Equal(t, "cleaned", cleaned.Status)
	assert.False(t, cleaned.MediaAvailable)
	assert.Equal(t, "old", cleaned.Older.ID)
	assert.Equal(t, "ep 1", cleaned.Newer.ID)
}

func TestEpisodeEndpointNotFound(t *testing.T) {
	srv := newEpisodeServer(t, true)

	code, _, raw := getEpisode(t, srv, "/api/v1/feeds/nope/episodes/old")
	assert.Equal(t, http.StatusNotFound, code)
	assert.Contains(t, raw, "feed not found")

	code, _, raw = getEpisode(t, srv, "/api/v1/feeds/news.daily/episodes/nope")
	assert.Equal(t, http.StatusNotFound, code)
	assert.Contains(t, raw, "episode not found")
}

// Without the update manager's media routes nothing can be played, so no media is available.
func TestEpisodeEndpointWithoutMediaRoutes(t *testing.T) {
	srv := newEpisodeServer(t, false)
	code, old, raw := getEpisode(t, srv, "/api/v1/feeds/news.daily/episodes/old")
	require.Equal(t, http.StatusOK, code, raw)
	assert.True(t, old.Downloaded)
	assert.False(t, old.MediaAvailable)
}
