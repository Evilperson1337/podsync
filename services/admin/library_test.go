package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/audiobookshelf"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// adminGet sends a GET as the proxy-authenticated user alice.
func adminGet(srv *Server, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "alice")
	return serve(srv, req)
}

func TestLibraryEndpoint(t *testing.T) {
	runtime := fakeRuntime{feeds: []FeedRuntime{
		{Config: &feed.Config{ID: "news", URL: "https://www.youtube.com/channel/UC123", Format: model.FormatAudio,
			Custom: feed.Custom{Title: "Morning News", Author: "Ada", Category: "News", CoverArt: "https://img.example/news.jpg"}}, Schedule: "@every 6h0m0s",
			RSSURL: "https://pods.example/news.xml"},
		{Config: &feed.Config{ID: "pod", URL: "https://soundcloud.com/some/sets/pod", Format: model.FormatAudio,
			Audiobookshelf: audiobookshelf.FeedConfig{Enabled: true, Directory: "Pod Show"}}, Schedule: "0 3 * * *"},
		{Config: &feed.Config{ID: "fresh", URL: "https://vimeo.com/channels/staffpicks", Format: model.FormatVideo}},
		{Config: &feed.Config{ID: "odd", URL: "https://example.com/feed.xml", Format: model.FormatAudio}},
	}}
	srv, database := newTestServer(t, proxyConfig(), runtime)

	failed := time.Now().Add(-time.Hour).UTC()
	require.NoError(t, database.AddFeed(t.Context(), "news", &model.Feed{
		ID: "news", Title: "Source Title", Author: "Source Author", CoverArt: "https://img.example/channel.jpg",
		LastFailureAt: failed,
		LastFailure:   `Get "https://youtube.googleapis.com/youtube/v3/channels?key=SECRET&part=id": 403`,
		Episodes:      []*model.Episode{{ID: "1", Status: model.EpisodePublished}, {ID: "2", Status: model.EpisodeError}},
	}))
	require.NoError(t, database.AddFeed(t.Context(), "pod", &model.Feed{
		ID: "pod", Title: "Pod Show", Author: "Bea", CoverArt: "https://img.example/pod.png", LastSuccessAt: failed,
		Episodes: []*model.Episode{
			{ID: "1", Status: model.EpisodePublished, AudiobookshelfLink: &model.HardlinkRecord{}},
			{ID: "2", Status: model.EpisodeNew, ReasonCode: model.ReasonEntitlementRequired},
		},
	}))

	rec := adminGet(srv, "/api/v1/library")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.NotContains(t, rec.Body.String(), "SECRET", "an API key quoted in a failure never leaves the server")

	var library Library
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &library))
	byID := map[string]LibraryFeed{}
	ids := make([]string, 0, len(library.Feeds))
	for _, f := range library.Feeds {
		byID[f.ID] = f
		ids = append(ids, f.ID)
	}
	assert.Equal(t, []string{"fresh", "news", "odd", "pod"}, ids, "sorted by ID")

	news := byID["news"]
	assert.Equal(t, "Morning News", news.Title, "the configured title wins")
	assert.Equal(t, "Ada", news.Author, "the configured author wins")
	assert.Equal(t, "News", news.Category)
	assert.Equal(t, "youtube", news.Provider)
	assert.Equal(t, "https://www.youtube.com/channel/UC123", news.URL)
	assert.Equal(t, "audio", news.Format)
	assert.Equal(t, "@every 6h0m0s", news.Schedule)
	assert.Equal(t, map[string]int{"published": 1, "error": 1}, news.Episodes)
	require.NotNil(t, news.LastFailureAt)
	assert.Nil(t, news.LastSuccessAt)
	assert.Equal(t, `Get "https://youtube.googleapis.com/youtube/v3/channels?…": 403`, news.LastFailure)
	assert.True(t, strings.HasPrefix(news.ArtworkURL, "/api/v1/feeds/news/artwork?v="), news.ArtworkURL)
	assert.Equal(t, "https://pods.example/news.xml", news.RSSURL)

	pod := byID["pod"]
	assert.Equal(t, "Pod Show", pod.Title, "the source's title when none is configured")
	assert.Equal(t, "Bea", pod.Author)
	assert.Equal(t, "soundcloud", pod.Provider)
	assert.Equal(t, &AudiobookshelfStatus{Directory: "Pod Show", Linked: 1}, pod.Audiobookshelf)
	assert.Equal(t, 1, pod.PremiumSkipped, "an episode waiting on an entitled session")
	assert.Nil(t, byID["news"].Audiobookshelf)
	assert.NotEqual(t, news.ArtworkURL[strings.Index(news.ArtworkURL, "?"):], pod.ArtworkURL[strings.Index(pod.ArtworkURL, "?"):], "the version follows the source")

	fresh := byID["fresh"]
	assert.Equal(t, "fresh", fresh.Title, "a feed that never synced is named by its ID")
	assert.Equal(t, "vimeo", fresh.Provider)
	assert.Empty(t, fresh.ArtworkURL, "no artwork: the interface shows its placeholder")
	assert.Empty(t, fresh.RSSURL, "no public address when the runtime does not know it")
	assert.Empty(t, fresh.Episodes)
	assert.NotNil(t, fresh.Episodes, "always an object")

	assert.Empty(t, byID["odd"].Provider, "an address Podsync does not recognise has no provider")
}

func TestFeedStatusShowsIndependentLifecycleFlags(t *testing.T) {
	status := feedStatus(FeedRuntime{Config: &feed.Config{ID: "one"}, Paused: true, Archived: true, Unpublished: true, Retired: true}, nil)
	assert.True(t, status.Paused)
	assert.True(t, status.Archived)
	assert.True(t, status.Unpublished)
	assert.True(t, status.Retired)
	feed := libraryFeed(FeedRuntime{Config: &feed.Config{ID: "one"}, Paused: true, Unpublished: true}, nil)
	assert.True(t, feed.Paused)
	assert.False(t, feed.Archived)
	assert.True(t, feed.Unpublished)
	assert.False(t, feed.Retired)
}

func TestLibraryArtworkVersionFollowsCoverArt(t *testing.T) {
	a := libraryFeed(FeedRuntime{Config: &feed.Config{ID: "x", Custom: feed.Custom{CoverArt: "https://img.example/a.jpg"}}}, nil)
	b := libraryFeed(FeedRuntime{Config: &feed.Config{ID: "x", Custom: feed.Custom{CoverArt: "https://img.example/b.jpg"}}}, nil)
	assert.NotEqual(t, a.ArtworkURL, b.ArtworkURL)
	encoded := libraryFeed(FeedRuntime{Config: &feed.Config{ID: "a b/c", Custom: feed.Custom{CoverArt: "https://img.example/a.jpg"}}}, nil)
	assert.True(t, strings.HasPrefix(encoded.ArtworkURL, "/api/v1/feeds/a%20b%2Fc/artwork?v="), encoded.ArtworkURL)
}
