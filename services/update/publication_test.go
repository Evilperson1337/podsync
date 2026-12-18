package update

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/override"
)

func TestPublicationServicePersistsXMLSummary(t *testing.T) {
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	defer database.Close()

	storage, err := fs.NewLocal(t.TempDir(), false)
	require.NoError(t, err)
	service := NewPublicationService(database, storage, map[string]*feed.Config{}, "https://podsync.test")
	feedConfig := &feed.Config{ID: "sample", Format: model.FormatAudio}
	require.NoError(t, database.AddFeed(context.Background(), "sample", &model.Feed{
		ID:      "sample",
		Format:  model.FormatAudio,
		ItemURL: "https://example.com/channel",
		Episodes: []*model.Episode{{
			ID:          "ep1",
			Title:       "Episode",
			Description: "Description",
			Status:      model.EpisodeStored,
			PubDate:     time.Now().UTC(),
			Size:        10,
		}},
	}))

	require.NoError(t, service.PublishFeedXML(context.Background(), feedConfig))
	summary, err := database.GetPublicationSummary(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "sample", summary.LastXMLFeedID)
	assert.Equal(t, 1, summary.XMLBuildCount)
	assert.Equal(t, "xml", summary.LastPublicationType)
	storedFeed, err := database.GetFeed(context.Background(), "sample")
	require.NoError(t, err)
	assert.True(t, storedFeed.LastSuccessAt.IsZero())
}

func TestPublicationUsesOverrideWithoutChangingSyncedTitle(t *testing.T) {
	ctx := context.Background()
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	defer database.Close()
	management, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer management.Close()
	require.NoError(t, management.SaveManagement(ctx, mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	storage, err := fs.NewLocal(t.TempDir(), false)
	require.NoError(t, err)
	config := &feed.Config{ID: "show", Format: model.FormatAudio, Custom: feed.Custom{Title: "Configured title"}, OPML: true}
	service := NewPublicationService(database, storage, map[string]*feed.Config{"show": config}, "https://podsync.test")
	service.SetOverrides(management)
	require.NoError(t, database.AddFeed(ctx, "show", &model.Feed{ID: "show", Title: "Synced title", Description: "Description", ItemURL: "https://example.com/show", Episodes: []*model.Episode{{ID: "ep", Title: "Synced episode", Status: model.EpisodeStored, PubDate: time.Now(), Size: 10}}}))
	_, err = management.SetOverride(ctx, override.Target{FeedID: "show"}, "title", "Manual title", "editor")
	require.NoError(t, err)
	_, err = management.SetOverride(ctx, override.Target{FeedID: "show", EpisodeID: "ep"}, "title", "Manual episode", "editor")
	require.NoError(t, err)
	require.NoError(t, service.PublishFeedXML(ctx, config))
	require.NoError(t, service.PublishOPML(ctx))
	xml, err := os.ReadFile(filepath.Join(storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	assert.Contains(t, string(xml), "Manual title")
	assert.Contains(t, string(xml), "Manual episode")
	opml, err := os.ReadFile(filepath.Join(storage.RootDir(), "podsync.opml"))
	require.NoError(t, err)
	assert.Contains(t, string(opml), "Manual title")

	require.NoError(t, database.AddFeed(ctx, "show", &model.Feed{ID: "show", Title: "New synced title", Description: "Description", ItemURL: "https://example.com/show"}))
	stored, err := database.GetFeed(ctx, "show")
	require.NoError(t, err)
	assert.Equal(t, "New synced title", stored.Title)
	assert.Equal(t, "Synced episode", stored.Episodes[0].Title)
	visible, err := (override.ReadStorage{Storage: database, Overrides: management}).GetFeed(ctx, "show")
	require.NoError(t, err)
	assert.Equal(t, "Manual title", visible.Title)
	assert.Equal(t, "Manual episode", visible.Episodes[0].Title)
	require.NoError(t, service.PublishFeedXML(ctx, config))
	xml, err = os.ReadFile(filepath.Join(storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	assert.Contains(t, string(xml), "Manual title")
	require.NoError(t, management.ClearOverride(ctx, override.Target{FeedID: "show"}, override.FieldTitle))
	require.NoError(t, service.PublishFeedXML(ctx, config))
	xml, err = os.ReadFile(filepath.Join(storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	assert.Contains(t, string(xml), "Configured title")
	assert.NotContains(t, string(xml), "Manual title")
	config.Custom.Title = ""
	require.NoError(t, service.PublishFeedXML(ctx, config))
	xml, err = os.ReadFile(filepath.Join(storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	assert.Contains(t, string(xml), "New synced title")
}

func TestOPMLExcludesUnpublishedAndRestoresSavedPreference(t *testing.T) {
	ctx := context.Background()
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	defer database.Close()
	management, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer management.Close()
	require.NoError(t, management.SaveManagement(ctx, mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	storage, err := fs.NewLocal(t.TempDir(), false)
	require.NoError(t, err)
	config := &feed.Config{ID: "show", Format: model.FormatAudio, OPML: true}
	service := NewPublicationService(database, storage, map[string]*feed.Config{"show": config}, "https://podsync.test")
	service.lifecycle = management
	require.NoError(t, database.AddFeed(ctx, "show", &model.Feed{ID: "show", Title: "Show", Description: "Description", ItemURL: "https://example.com/show"}))
	readOPML := func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(storage.RootDir(), "podsync.opml"))
		require.NoError(t, err)
		return string(data)
	}
	require.NoError(t, service.PublishOPML(ctx))
	assert.Contains(t, readOPML(), "https://podsync.test/show.xml")

	state, err := management.FeedLifecycle(ctx, "show")
	require.NoError(t, err)
	state, err = management.ApplyFeedActionWithPreference(ctx, "show", state.Revision, mgmtstore.ActionUnpublish, true)
	require.NoError(t, err)
	require.NoError(t, service.PublishOPML(ctx))
	assert.NotContains(t, readOPML(), "https://podsync.test/show.xml", "an unpublished feed is excluded from OPML")

	// Even if the configured preference changes while unpublished, republish restores the saved one.
	service.SetFeeds(map[string]*feed.Config{"show": {ID: "show", Format: model.FormatAudio, OPML: false}})
	state, err = management.ApplyFeedActionWithPreference(ctx, "show", state.Revision, mgmtstore.ActionRepublish, true)
	require.NoError(t, err)
	require.NoError(t, service.PublishOPML(ctx))
	assert.Contains(t, readOPML(), "https://podsync.test/show.xml", "republish follows the saved OPML preference")
}

// META-01: a manual episode title and description survive a later source sync in the RSS and in
// what listeners read, and the item keeps its GUID.
func TestEpisodeOverrideSurvivesSyncAndKeepsItsGUID(t *testing.T) {
	ctx := context.Background()
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	defer database.Close()
	management, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer management.Close()
	require.NoError(t, management.SaveManagement(ctx, mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	storage, err := fs.NewLocal(t.TempDir(), false)
	require.NoError(t, err)
	config := &feed.Config{ID: "show", Format: model.FormatAudio}
	service := NewPublicationService(database, storage, map[string]*feed.Config{"show": config}, "https://podsync.test")
	service.SetOverrides(management)
	require.NoError(t, database.AddFeed(ctx, "show", &model.Feed{ID: "show", Title: "Show", ItemURL: "https://example.com/show", Episodes: []*model.Episode{
		{ID: "ep-1", Title: "Synced title", Description: "Synced description", Status: model.EpisodeStored, PubDate: time.Now(), Size: 10},
	}}))
	target := override.Target{FeedID: "show", EpisodeID: "ep-1"}
	_, err = management.SetOverride(ctx, target, "title", "Manual title", "editor")
	require.NoError(t, err)
	_, err = management.SetOverride(ctx, target, "description", "Manual description", "editor")
	require.NoError(t, err)

	type item struct {
		GUID        string `xml:"guid"`
		Title       string `xml:"title"`
		Description string `xml:"description"`
	}
	items := func() []item {
		require.NoError(t, service.PublishFeedXML(ctx, config))
		data, err := os.ReadFile(filepath.Join(storage.RootDir(), "show.xml"))
		require.NoError(t, err)
		var rss struct {
			Items []item `xml:"channel>item"`
		}
		require.NoError(t, xml.Unmarshal(data, &rss))
		return rss.Items
	}
	before := items()
	require.Len(t, before, 1)
	assert.Equal(t, item{GUID: "ep-1", Title: "Manual title", Description: "Manual description"}, before[0])

	// The source sync writes new source values onto the stored episode.
	require.NoError(t, database.UpdateEpisode("show", "ep-1", func(e *model.Episode) error {
		e.Title, e.Description = "Renamed at the source", "New source description"
		return nil
	}))
	assert.Equal(t, before, items(), "the sync changes nothing in the RSS item")
	visible, err := (override.ReadStorage{Storage: database, Overrides: management}).GetEpisode(ctx, "show", "ep-1")
	require.NoError(t, err)
	assert.Equal(t, "Manual title", visible.Title, "listeners read the manual title")
	assert.Equal(t, "Manual description", visible.Description)
	stored, err := database.GetEpisode(ctx, "show", "ep-1")
	require.NoError(t, err)
	assert.Equal(t, "Renamed at the source", stored.Title, "the synced value is kept beneath the override")
}

// PUB-01: a published RSS revision parses as XML, has one item per published episode with a unique
// GUID and a valid date, and each enclosure states the episode's size and its media type, with an
// address under the server's hostname.
func TestPublishedRSSRevisionIsValid(t *testing.T) {
	ctx := context.Background()
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	defer database.Close()
	storage, err := fs.NewLocal(t.TempDir(), false)
	require.NoError(t, err)
	config := &feed.Config{ID: "show", Format: model.FormatAudio}
	service := NewPublicationService(database, storage, map[string]*feed.Config{"show": config}, "https://podsync.test")
	published := time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)
	require.NoError(t, database.AddFeed(ctx, "show", &model.Feed{ID: "show", Title: "Show", Format: model.FormatAudio, ItemURL: "https://example.com/show", Episodes: []*model.Episode{
		{ID: "ep-1", Title: "One", Status: model.EpisodeStored, PubDate: published, Size: 1234},
		{ID: "ep-2", Title: "Two", Status: model.EpisodeStored, PubDate: published.Add(24 * time.Hour), Size: 5678},
		{ID: "ep-3", Title: "Not downloaded", Status: model.EpisodeNew, PubDate: published.Add(48 * time.Hour)},
	}}))
	require.NoError(t, service.PublishFeedXML(ctx, config))
	data, err := os.ReadFile(filepath.Join(storage.RootDir(), "show.xml"))
	require.NoError(t, err)

	var rss struct {
		Items []struct {
			GUID      string `xml:"guid"`
			PubDate   string `xml:"pubDate"`
			Enclosure struct {
				URL    string `xml:"url,attr"`
				Length string `xml:"length,attr"`
				Type   string `xml:"type,attr"`
			} `xml:"enclosure"`
		} `xml:"channel>item"`
	}
	require.NoError(t, xml.Unmarshal(data, &rss), "the revision parses as XML")
	sizes := map[string]int64{"ep-1": 1234, "ep-2": 5678}
	dates := map[string]time.Time{"ep-1": published, "ep-2": published.Add(24 * time.Hour)}
	require.Len(t, rss.Items, len(sizes), "only published episodes are items")
	seen := map[string]bool{}
	for _, item := range rss.Items {
		assert.False(t, seen[item.GUID], "GUID %s is repeated", item.GUID)
		seen[item.GUID] = true
		require.Contains(t, sizes, item.GUID)
		date, err := time.Parse(time.RFC1123Z, item.PubDate)
		require.NoError(t, err, "pubDate %q is an RFC 1123 date", item.PubDate)
		assert.True(t, dates[item.GUID].Equal(date), item.GUID)
		length, err := strconv.ParseInt(item.Enclosure.Length, 10, 64)
		require.NoError(t, err)
		assert.Equal(t, sizes[item.GUID], length, item.GUID)
		assert.Equal(t, "audio/mpeg", item.Enclosure.Type, item.GUID)
		assert.Equal(t, "https://podsync.test/show/"+item.GUID+".mp3", item.Enclosure.URL)
	}
}
