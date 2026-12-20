package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/overlay"
)

func TestReviewModeKeepsSourceWhileDefaultStillAppliesRSS(t *testing.T) {
	ctx := context.Background()
	rss := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<rss xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel><item>
			<title>Episode One!</title><description>RSS description</description>
			<itunes:season>2</itunes:season><pubDate>Mon, 02 Jan 2006 15:04:05 -0700</pubDate>
		</item></channel></rss>`))
	}))
	defer rss.Close()
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	defer database.Close()
	management, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer management.Close()
	require.NoError(t, management.SaveManagement(ctx, mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	cfg := &feed.Config{ID: "show", Custom: feed.Custom{RSSMetadataURL: rss.URL}}
	u := &Manager{db: database, overlay: overlay.NewManager(overlay.NewRSSProvider(rss.Client())), reviews: management}
	u.buildFeed = func(context.Context, *feed.Config) (*model.Feed, error) {
		return &model.Feed{ID: "show", Title: "Show", Episodes: []*model.Episode{{ID: "ep", Title: "Episode One", Description: "Source description", PubDate: time.Date(2006, 1, 2, 22, 4, 5, 0, time.UTC)}}}, nil
	}
	_, err = u.updateFeed(ctx, cfg)
	require.NoError(t, err)
	stored, err := database.GetEpisode(ctx, "show", "ep")
	require.NoError(t, err)
	assert.Equal(t, "Episode One!", stored.Title, "review is off by default")
	assert.Equal(t, "RSS description", stored.Description)
	items, err := management.Reviews(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, items)

	require.NoError(t, management.SetReviewEnabled(ctx, "show", true))
	_, err = u.updateFeed(ctx, cfg)
	require.NoError(t, err)
	stored, err = database.GetEpisode(ctx, "show", "ep")
	require.NoError(t, err)
	assert.Equal(t, "Episode One", stored.Title)
	assert.Equal(t, "Source description", stored.Description)
	assert.Equal(t, 2, stored.Season, "non-reviewable RSS metadata still applies")
	items, err = management.Reviews(ctx, "show")
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, "pending", items[0].Status)
}
