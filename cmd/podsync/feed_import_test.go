package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// normalizedFeed is a feed's effective settings, with the alias fields cleared and SponsorBlock
// resolved the way the runtime resolves it. Two configurations are equivalent when these match.
func normalizedFeed(f *feed.Config) feed.Config {
	out := *f
	out.FeedCustom = feed.Custom{}
	out.Custom.SponsorBlock = f.Custom.SponsorBlockConfig()
	out.Custom.SponsorBlockEnabled = false
	out.Custom.SponsorBlockCategories = nil
	return out
}

func openTestStore(t *testing.T) *mgmtstore.Store {
	t.Helper()
	s, _, err := mgmtstore.Open(context.Background(), filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func readFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(parityFixture)
	require.NoError(t, err)
	return data
}

// withFeeds replaces the feeds of the fixture document and renders it.
func withFeeds(t *testing.T, data []byte, feeds map[string]interface{}) []byte {
	t.Helper()
	document, err := parseConfigDocument(configFormatTOML, data)
	require.NoError(t, err)
	document["feeds"] = feeds
	out, err := renderConfig(configFormatTOML, document, configSchema())
	require.NoError(t, err)
	return out
}

func canonicalOf(t *testing.T, raw map[string]interface{}) map[string]interface{} {
	t.Helper()
	out, err := canonicalFeedTable(raw)
	require.NoError(t, err)
	return out
}

func TestCanonicalFeedTableMergesAliasesLikeTheRuntime(t *testing.T) {
	// A non-empty alias string overrides custom.
	out := canonicalOf(t, map[string]interface{}{
		"url":         "https://example.test",
		"custom":      map[string]interface{}{"title": "Original"},
		"feed_custom": map[string]interface{}{"title": "Alias"},
	})
	assert.Equal(t, map[string]interface{}{"title": "Alias"}, out["custom"])
	assert.NotContains(t, out, "feed_custom")

	// false does not override true, because the runtime only merges true.
	out = canonicalOf(t, map[string]interface{}{
		"custom":      map[string]interface{}{"explicit": true},
		"feed_custom": map[string]interface{}{"explicit": false, "author": "A"},
	})
	assert.Equal(t, map[string]interface{}{"explicit": true, "author": "A"}, out["custom"])

	// An empty alias value is kept when custom does not set the key, so it stays present.
	out = canonicalOf(t, map[string]interface{}{
		"feed_custom": map[string]interface{}{"title": "", "author": "A"},
	})
	assert.Equal(t, map[string]interface{}{"title": "", "author": "A"}, out["custom"])

	// An all-zero feed_custom is skipped, as mergeFeedCustom skips it. Only an empty list here.
	out = canonicalOf(t, map[string]interface{}{
		"custom":      map[string]interface{}{"subcategories": []interface{}{"News"}},
		"feed_custom": map[string]interface{}{"subcategories": []interface{}{}},
	})
	assert.Equal(t, map[string]interface{}{"subcategories": []interface{}{"News"}}, out["custom"])
}

func TestCanonicalFeedTableResolvesFlatSponsorBlock(t *testing.T) {
	// Flat keys with no nested table become the nested table.
	out := canonicalOf(t, map[string]interface{}{
		"custom": map[string]interface{}{"sponsorBlockEnabled": true, "sponsorBlockCategories": []interface{}{"sponsor"}},
	})
	assert.Equal(t, map[string]interface{}{
		"sponsorblock": map[string]interface{}{"enabled": true, "categories": []interface{}{"sponsor"}},
	}, out["custom"])

	// An active nested table wins, and the flat keys are dropped.
	out = canonicalOf(t, map[string]interface{}{
		"custom": map[string]interface{}{
			"sponsorBlockEnabled": true,
			"sponsorblock":        map[string]interface{}{"enabled": false, "categories": []interface{}{"outro"}},
		},
	})
	assert.Equal(t, map[string]interface{}{
		"sponsorblock": map[string]interface{}{"enabled": false, "categories": []interface{}{"outro"}},
	}, out["custom"])

	// An inactive nested table with only min_votes loses to the flat keys, and min_votes is
	// dropped, because the runtime resolution ignores it.
	out = canonicalOf(t, map[string]interface{}{
		"custom": map[string]interface{}{
			"sponsorBlockEnabled": true,
			"sponsorblock":        map[string]interface{}{"min_votes": int64(3)},
		},
	})
	assert.Equal(t, map[string]interface{}{
		"sponsorblock": map[string]interface{}{"enabled": true},
	}, out["custom"])
}

// The 15-feed fixture survives import, export, and import again with the same effective settings.
func TestImportExportRoundTripKeepsEffectiveSettings(t *testing.T) {
	ctx := context.Background()
	data := readFixture(t)
	original, err := loadConfigData(parityFixture, data)
	require.NoError(t, err)

	store := openTestStore(t)
	_, err = importConfigFile(ctx, store, parityFixture, data)
	require.NoError(t, err)

	exported, err := exportFeeds(ctx, store, false)
	require.NoError(t, err)
	reloadedData := withFeeds(t, data, exported)
	reloaded, err := loadConfigData(parityFixture, reloadedData)
	require.NoError(t, err, "the exported configuration must load")

	require.Len(t, reloaded.Feeds, len(original.Feeds))
	for id, f := range original.Feeds {
		require.Contains(t, reloaded.Feeds, id)
		assert.Equal(t, normalizedFeed(f), normalizedFeed(reloaded.Feeds[id]), "feeds.%s effective settings changed", id)
	}

	// Importing the export again gives the same canonical tables.
	first, err := importFeeds(parityFixture, data)
	require.NoError(t, err)
	second, err := importFeeds(parityFixture, reloadedData)
	require.NoError(t, err)
	require.Len(t, second, len(first))
	for i := range first {
		assert.Equal(t, first[i].Canonical, second[i].Canonical, "feeds.%s canonical form is not stable", first[i].ID)
	}
}

// CFG-01: the 15-feed fixture imports into an isolated store as exactly 15 feeds, and no token
// from its [tokens] table reaches the store's files or the exported feeds.
func TestFixtureImportKeepsFifteenFeedsAndNoSecrets(t *testing.T) {
	ctx := context.Background()
	fixture := string(readFixture(t))
	secrets := []string{"synthetic-youtube-key-1", "synthetic-youtube-key-2", "synthetic-vimeo-key"}
	for _, secret := range secrets {
		require.Contains(t, fixture, secret, "the fixture must hold the token this test looks for")
	}

	dir := t.TempDir()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(dir, "management.db"))
	require.NoError(t, err)
	imported, err := importConfigFile(ctx, store, parityFixture, []byte(fixture))
	require.NoError(t, err)
	assert.Equal(t, 15, imported)
	stored, err := store.Feeds(ctx)
	require.NoError(t, err)
	assert.Len(t, stored, 15)
	exported, err := exportFeeds(ctx, store, false)
	require.NoError(t, err)
	assert.Len(t, exported, 15)
	require.NoError(t, store.Close())

	for _, secret := range secrets {
		assert.NotContains(t, fmt.Sprintf("%v", exported), secret, "the exported feeds hold a token")
	}
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		require.NoError(t, err)
		for _, secret := range secrets {
			assert.NotContains(t, string(data), secret, "%s holds a token", file.Name())
		}
	}
}

// Absent, explicit false, zero, and empty stay distinct through the import.
func TestImportKeepsPresence(t *testing.T) {
	imports, err := importFeeds(parityFixture, readFixture(t))
	require.NoError(t, err)
	byID := map[string]feedImport{}
	for _, f := range imports {
		byID[f.ID] = f
	}

	assert.Equal(t, []string{"url"}, byID["feed01"].Present, "feed01 sets nothing but its URL")
	assert.Equal(t, []string{"opml", "page_size", "private_feed", "url"}, byID["feed02"].Present)
	assert.Contains(t, byID["feed03"].Present, "custom.explicit")
	assert.Contains(t, byID["feed03"].Present, "custom.title")

	// Explicit values survive into the canonical table, not only the record.
	assert.Equal(t, int64(0), byID["feed02"].Canonical["page_size"])
	assert.Equal(t, false, byID["feed02"].Canonical["private_feed"])
	custom := byID["feed03"].Canonical["custom"].(map[string]interface{})
	assert.Equal(t, "", custom["title"])
	assert.Equal(t, false, custom["explicit"])
	assert.NotContains(t, byID["feed01"].Canonical, "page_size", "absent stays absent")

	// The alias keys are kept in the raw table that goes into the import record.
	assert.Contains(t, byID["feed09"].Raw, "feed_custom")
	assert.NotContains(t, byID["feed09"].Canonical, "feed_custom")
}

func TestImportRunsOnce(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	_, err := importConfigFile(ctx, store, parityFixture, readFixture(t))
	require.NoError(t, err)

	_, err = importConfigFile(ctx, store, parityFixture, readFixture(t))
	require.Error(t, err)
	assert.True(t, errors.Is(err, mgmtstore.ErrAlreadyImported))
}

func TestImportRefusesAConfigurationThatDoesNotLoad(t *testing.T) {
	_, err := importFeeds("config.toml", []byte(`[feeds.bad]
url = ""
`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nothing was imported")
}

func TestReimportPreviewsThenApplies(t *testing.T) {
	ctx := context.Background()
	data := readFixture(t)
	store := openTestStore(t)
	_, err := importConfigFile(ctx, store, parityFixture, data)
	require.NoError(t, err)

	document, err := parseConfigDocument(configFormatTOML, data)
	require.NoError(t, err)
	feeds := document["feeds"].(map[string]interface{})
	feeds["feed04"].(map[string]interface{})["cron_schedule"] = "0 */4 * * *"
	feeds["feed16"] = map[string]interface{}{"url": "https://www.youtube.com/channel/SYNTHETIC16"}
	delete(feeds, "feed01")
	edited := withFeeds(t, data, feeds)

	plan, err := previewReimport(ctx, store, parityFixture, edited)
	require.NoError(t, err)
	assert.Equal(t, []string{"feed16"}, plan.Added)
	assert.Equal(t, []string{"feed01"}, plan.NotInFile)
	assert.Equal(t, map[string][]string{"feed04": {"cron_schedule"}}, plan.Changed)
	assert.Len(t, plan.Unchanged, 13)

	// The preview writes nothing.
	stored, err := store.Feeds(ctx)
	require.NoError(t, err)
	assert.Len(t, stored, 15)

	require.NoError(t, applyReimport(ctx, store, parityFixture, plan))
	stored, err = store.Feeds(ctx)
	require.NoError(t, err)
	ids := make([]string, 0, len(stored))
	for _, f := range stored {
		ids = append(ids, f.ID)
		if f.ID == "feed04" {
			assert.Equal(t, int64(2), f.Revision)
		}
	}
	assert.Contains(t, ids, "feed01", "a re-import without the removal confirmation keeps every feed")
	assert.Contains(t, ids, "feed16")

	again, err := previewReimport(ctx, store, parityFixture, edited)
	require.NoError(t, err)
	assert.Empty(t, again.Added)
	assert.Equal(t, []string{"feed01"}, again.NotInFile)
	assert.Empty(t, again.Changed)
	assert.True(t, again.empty())
}

func TestReimportRefusesAStalePreview(t *testing.T) {
	ctx := context.Background()
	data := readFixture(t)
	store := openTestStore(t)
	_, err := importConfigFile(ctx, store, parityFixture, data)
	require.NoError(t, err)

	document, err := parseConfigDocument(configFormatTOML, data)
	require.NoError(t, err)
	feeds := document["feeds"].(map[string]interface{})
	feeds["feed04"].(map[string]interface{})["cron_schedule"] = "0 */4 * * *"
	first := withFeeds(t, data, feeds)
	feeds["feed04"].(map[string]interface{})["cron_schedule"] = "0 */5 * * *"
	second := withFeeds(t, data, feeds)

	stale, err := previewReimport(ctx, store, parityFixture, first)
	require.NoError(t, err)
	fresh, err := previewReimport(ctx, store, parityFixture, second)
	require.NoError(t, err)
	require.NoError(t, applyReimport(ctx, store, parityFixture, fresh))

	err = applyReimport(ctx, store, parityFixture, stale)
	require.Error(t, err)
	assert.True(t, errors.Is(err, mgmtstore.ErrRevisionConflict))

	stored, err := store.Feeds(ctx)
	require.NoError(t, err)
	for _, f := range stored {
		if f.ID == "feed04" {
			table, err := parseFeedDocument(f.ID, f.Settings)
			require.NoError(t, err)
			assert.Equal(t, "0 */5 * * *", table["cron_schedule"], "the stale preview wrote nothing")
		}
	}
}

func TestExportVerbatimKeepsAliasesOfUnchangedFeeds(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	_, err := importConfigFile(ctx, store, parityFixture, readFixture(t))
	require.NoError(t, err)

	verbatim, err := exportFeeds(ctx, store, true)
	require.NoError(t, err)
	assert.Contains(t, verbatim["feed09"], "feed_custom", "an unchanged feed exports as written")

	canonical, err := exportFeeds(ctx, store, false)
	require.NoError(t, err)
	assert.NotContains(t, canonical["feed09"], "feed_custom")

	rendered, err := renderFeedsExport(canonical)
	require.NoError(t, err)
	assert.Contains(t, string(rendered), "[feeds.feed09")
}

const settingsConfig = `[downloader]
self_update = false
timeout = 15

[cleanup]
keep_last = 4

[feeds.show]
url = "https://www.youtube.com/channel/SYNTHETIC"
`

// The global management settings travel with the feeds, explicit false included.
func TestImportCarriesTheGlobalManagementSettings(t *testing.T) {
	ctx := context.Background()
	path := writeConfigFile(t, "config.toml", settingsConfig)
	store := openTestStore(t)
	count, err := importConfigFile(ctx, store, path, []byte(settingsConfig))
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	settings, ok, err := store.Settings(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	document, err := parseConfigDocument(configFormatTOML, []byte(settings.Settings))
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{
		"cleanup":    map[string]interface{}{"keep_last": int64(4)},
		"downloader": map[string]interface{}{"self_update": false, "timeout": int64(15)},
	}, document)
}

func TestReimportPreviewsAndAppliesTheGlobalManagementSettings(t *testing.T) {
	ctx := context.Background()
	path := writeConfigFile(t, "config.toml", settingsConfig)
	store := openTestStore(t)
	_, err := importConfigFile(ctx, store, path, []byte(settingsConfig))
	require.NoError(t, err)

	edited := []byte(strings.Replace(settingsConfig, "keep_last = 4", "keep_last = 9", 1))
	plan, err := previewReimport(ctx, store, path, edited)
	require.NoError(t, err)
	assert.Equal(t, []string{"cleanup.keep_last"}, plan.SettingsChanged)
	assert.Empty(t, plan.Changed)
	assert.False(t, plan.empty())

	require.NoError(t, applyReimport(ctx, store, path, plan))
	again, err := previewReimport(ctx, store, path, edited)
	require.NoError(t, err)
	assert.True(t, again.empty())
}
