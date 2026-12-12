package update

import (
	"context"
	"os"
	"path/filepath"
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
