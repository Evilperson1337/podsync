package update

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

func TestAccessDecision(t *testing.T) {
	tests := []struct {
		level      model.AccessLevel
		viewer     bool
		wantReason string
	}{
		{model.AccessPublic, false, ""},
		{model.AccessPublic, true, ""},
		{model.AccessPremium, false, model.ReasonEntitlementRequired},
		{model.AccessPremium, true, ""},
		{"", false, model.ReasonAccessLevelUnknown},
		{"", true, model.ReasonAccessLevelUnknown},
	}
	for _, tt := range tests {
		code, _ := accessDecision(tt.level, tt.viewer)
		assert.Equal(t, tt.wantReason, code, "level=%q viewer=%v", tt.level, tt.viewer)
	}
}

func TestProviderReportsAccessLevel(t *testing.T) {
	assert.True(t, providerReportsAccessLevel(&feed.Config{URL: "https://rumble.com/c/Example"}))
	assert.False(t, providerReportsAccessLevel(&feed.Config{URL: "https://youtube.com/channel/abc"}))
	assert.False(t, providerReportsAccessLevel(&feed.Config{URL: "not a url"}))
}

// TestManagerUpdateGatesRumbleEpisodesOnEntitlement covers the entitlement gate end to end: Premium
// and unknown-tier Rumble episodes are recorded as skipped (not failed) without a download attempt,
// and a Premium episode is downloaded once a run's discovery shows the session entitled, or once
// the source reclassifies it as public.
func TestManagerUpdateGatesRumbleEpisodesOnEntitlement(t *testing.T) {
	ctx := context.Background()
	database := newTestDB(t)
	storage := newTestLocalStorage(t)
	feedConfig := &feed.Config{
		ID:       "rumble",
		URL:      "https://rumble.com/c/Example",
		Format:   model.FormatAudio,
		PageSize: 10,
	}

	viewerPremium := false
	levels := map[string]model.AccessLevel{
		"pub":   model.AccessPublic,
		"prem":  model.AccessPremium,
		"early": model.AccessPremium,
		"unk":   "",
	}
	downloader := &fakeDownloader{content: map[string]string{"pub": "a", "prem": "b", "early": "c", "unk": "d"}}
	manager := &Manager{
		hostname:   "https://podsync.test",
		downloader: downloader,
		db:         database,
		fs:         storage,
		feeds:      map[string]*feed.Config{feedConfig.ID: feedConfig},
		buildFeed: func(_ context.Context, _ *feed.Config) (*model.Feed, error) {
			result := &model.Feed{ID: feedConfig.ID, Title: "Rumble", Format: model.FormatAudio, ViewerPremiumAccess: viewerPremium}
			for _, id := range []string{"pub", "prem", "early", "unk"} {
				result.Episodes = append(result.Episodes, &model.Episode{
					ID: id, Title: id, VideoURL: "https://rumble.com/" + id + ".html", Status: model.EpisodeNew, AccessLevel: levels[id],
				})
			}
			return result, nil
		},
	}

	status := func(id string) *model.Episode {
		episode, err := database.GetEpisode(ctx, feedConfig.ID, id)
		require.NoError(t, err)
		return episode
	}

	require.NoError(t, manager.Update(ctx, feedConfig))
	assert.Equal(t, []string{"pub"}, downloader.called, "only the public episode may be downloaded without entitlement")
	assert.Equal(t, model.EpisodeNew, status("prem").Status, "a skip is not a failure")
	assert.Equal(t, model.ReasonEntitlementRequired, status("prem").ReasonCode)
	assert.Equal(t, model.ReasonAccessLevelUnknown, status("unk").ReasonCode)

	levels["early"] = model.AccessPublic
	require.NoError(t, manager.Update(ctx, feedConfig))
	assert.Equal(t, model.AccessPublic, status("early").AccessLevel, "the stored tier follows the source")
	assert.Equal(t, model.EpisodePublished, status("early").Status)
	assert.NotContains(t, downloader.called, "prem")

	viewerPremium = true
	require.NoError(t, manager.Update(ctx, feedConfig))
	assert.Equal(t, model.EpisodePublished, status("prem").Status)
	assert.NotContains(t, downloader.called, "unk", "an unknown tier is never downloaded, even for an entitled session")
}

func TestManagerUpdateDoesNotRepairPremiumPublishedMediaWithoutCurrentEntitlement(t *testing.T) {
	ctx := context.Background()
	database := newTestDB(t)
	storage := newTestLocalStorage(t)
	feedConfig := &feed.Config{ID: "rumble", URL: "https://rumble.com/c/Example", Format: model.FormatAudio, PageSize: 10}
	downloader := &fakeDownloader{content: map[string]string{"prem": "premium audio"}}
	manager := &Manager{
		hostname: "https://podsync.test", downloader: downloader, db: database, fs: storage,
		feeds: map[string]*feed.Config{feedConfig.ID: feedConfig},
		buildFeed: func(_ context.Context, _ *feed.Config) (*model.Feed, error) {
			return &model.Feed{ID: feedConfig.ID, Title: "Rumble", ViewerPremiumAccess: false, Episodes: []*model.Episode{{
				ID: "prem", Title: "Premium", VideoURL: "https://rumble.com/prem.html", Status: model.EpisodeNew, AccessLevel: model.AccessPremium,
			}}}, nil
		},
	}
	require.NoError(t, database.AddFeed(ctx, feedConfig.ID, &model.Feed{ID: feedConfig.ID, Episodes: []*model.Episode{{
		ID: "prem", Title: "Premium", VideoURL: "https://rumble.com/prem.html", Status: model.EpisodePublished, AccessLevel: model.AccessPremium,
	}}}))
	require.NoError(t, manager.Update(ctx, feedConfig))
	assert.Empty(t, downloader.called)
	episode, err := database.GetEpisode(ctx, feedConfig.ID, "prem")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodePublished, episode.Status)
	assert.Equal(t, model.ReasonEntitlementRequired, episode.ReasonCode)
}

func TestManagerRecordsRumbleSessionChecks(t *testing.T) {
	m := &Manager{}
	episodes := []*model.Episode{{ID: "a"}}

	m.observeSession("yt", &model.Feed{Provider: model.ProviderYoutube, SessionAttached: true, Episodes: episodes})
	m.observeSession("anon", &model.Feed{Provider: model.ProviderRumble, SessionAttached: false, Episodes: episodes})
	m.observeSession("empty", &model.Feed{Provider: model.ProviderRumble, SessionAttached: true})
	_, ok := m.LastRumbleSessionCheck()
	assert.False(t, ok, "only a Rumble build that used the session and listed episodes is evidence")

	m.observeSession("show", &model.Feed{Provider: model.ProviderRumble, SessionAttached: true, ViewerPremiumAccess: true, Episodes: episodes})
	check, ok := m.LastRumbleSessionCheck()
	require.True(t, ok)
	assert.Equal(t, "show", check.FeedID)
	assert.True(t, check.PremiumAccess)
	assert.False(t, check.CheckedAt.IsZero())

	m.SetRumbleCookiesFile("")
	m.SetRumbleCookiesFile("")
	_, ok = m.LastRumbleSessionCheck()
	assert.True(t, ok, "re-applying the same path keeps the check")

	m.SetRumbleCookiesFile("/secrets/other.txt")
	_, ok = m.LastRumbleSessionCheck()
	assert.False(t, ok, "a different cookies file invalidates the check")
}
