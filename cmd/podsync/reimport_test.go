package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/safeguard"
)

func TestRunReimportPreviewsThenAppliesWithoutRemovingUnconfirmed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	content := "[database]\ndir = \"" + filepath.ToSlash(filepath.Join(dir, "db")) + "\"\n\n" + settingsConfig + `
[feeds.gone]
url = "https://www.youtube.com/channel/GONE"
`
	path := writeConfigFile(t, "config.toml", content)

	var out bytes.Buffer
	assert.Equal(t, 0, runReimport(ctx, path, false, safeguard.Request{}, &out))
	assert.Contains(t, out.String(), "has not been imported yet")

	// The first start imports the file.
	cfg, err := LoadConfig(path)
	require.NoError(t, err)
	store, err := openManagementStore(ctx, cfg.Database.ManagementFile)
	require.NoError(t, err)
	_, err = newManagedConfig(path, store).start(ctx)
	require.NoError(t, err)
	require.NoError(t, store.Close())

	edited := strings.Replace(content, "keep_last = 4", "keep_last = 5", 1)
	edited = strings.Replace(edited, "[feeds.gone]\nurl = \"https://www.youtube.com/channel/GONE\"\n", "[feeds.new]\nurl = \"https://www.youtube.com/channel/NEW\"\n", 1)
	edited = strings.Replace(edited, "channel/SYNTHETIC\"", "channel/SYNTHETIC\"\npage_size = 3", 1)
	require.NoError(t, os.WriteFile(path, []byte(edited), 0644))

	out.Reset()
	assert.Equal(t, 0, runReimport(ctx, path, false, safeguard.Request{}, &out))
	preview := out.String()
	assert.Contains(t, preview, "Add feeds: new")
	assert.Contains(t, preview, "Change feeds.show: page_size")
	assert.Contains(t, preview, "Change global settings: cleanup.keep_last")
	assert.Contains(t, preview, "Feeds missing from the file, kept unless you confirm their removal (1): gone")
	assert.Contains(t, preview, "Nothing was written")

	out.Reset()
	assert.Equal(t, 0, runReimport(ctx, path, true, safeguard.Request{}, &out))
	assert.Contains(t, out.String(), "Applied.")

	store, err = openManagementStore(ctx, cfg.Database.ManagementFile)
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	running, err := newManagedConfig(path, store).start(ctx)
	require.NoError(t, err)
	assert.Contains(t, running.Feeds, "new")
	assert.Contains(t, running.Feeds, "gone", "a re-import without the removal confirmation keeps every feed")
	assert.Equal(t, 3, running.Feeds["show"].PageSize)
	assert.Equal(t, 5, running.Cleanup.KeepLast)

	out.Reset()
	assert.Equal(t, 0, runReimport(ctx, path, true, safeguard.Request{}, &out))
	assert.Contains(t, out.String(), "Nothing to apply.")
}

// removalToken reads the token the preview printed.
func removalToken(t *testing.T, preview string) string {
	t.Helper()
	_, after, found := strings.Cut(preview, "--removal-token ")
	require.True(t, found, preview)
	token, _, _ := strings.Cut(after, " ")
	require.Len(t, token, 64)
	return token
}

func TestRunReimportRemovesMissingFeedsOnlyWithTheTypedCount(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	content := "[database]\ndir = \"" + filepath.ToSlash(filepath.Join(dir, "db")) + "\"\n\n" + settingsConfig + `
[feeds.gone]
url = "https://www.youtube.com/channel/GONE"

[feeds.lost]
url = "https://www.youtube.com/channel/LOST"
`
	path := writeConfigFile(t, "config.toml", content)
	cfg, err := LoadConfig(path)
	require.NoError(t, err)
	feedsInStore := func() []string {
		store, err := openManagementStore(ctx, cfg.Database.ManagementFile)
		require.NoError(t, err)
		defer func() { _ = store.Close() }()
		running, err := newManagedConfig(path, store).start(ctx)
		require.NoError(t, err)
		ids := make([]string, 0, len(running.Feeds))
		for id := range running.Feeds {
			ids = append(ids, id)
		}
		return ids
	}
	assert.ElementsMatch(t, []string{"show", "gone", "lost"}, feedsInStore(), "the first start imports every feed")

	edited := strings.Replace(content, "[feeds.gone]\nurl = \"https://www.youtube.com/channel/GONE\"\n", "[feeds.new]\nurl = \"https://www.youtube.com/channel/NEW\"\n", 1)
	edited = strings.Replace(edited, "[feeds.lost]\nurl = \"https://www.youtube.com/channel/LOST\"\n", "", 1)
	require.NoError(t, os.WriteFile(path, []byte(edited), 0644))

	var out bytes.Buffer
	require.Equal(t, 0, runReimport(ctx, path, false, safeguard.Request{}, &out))
	assert.Contains(t, out.String(), "kept unless you confirm their removal (2): gone, lost")
	assert.Contains(t, out.String(), "media files and episode records stay in storage")
	token := removalToken(t, out.String())

	for name, req := range map[string]safeguard.Request{
		"count without token": {Confirm: "2"},
		"token without count": {Token: token},
		"wrong count":         {Token: token, Confirm: "1"},
		"count with spaces":   {Token: token, Confirm: " 2"},
		"count in words":      {Token: token, Confirm: "two"},
		"stale token":         {Token: strings.Repeat("0", 64), Confirm: "2"},
	} {
		out.Reset()
		assert.Equal(t, 1, runReimport(ctx, path, true, req, &out), name)
		assert.Contains(t, out.String(), "nothing was written", name)
		assert.ElementsMatch(t, []string{"show", "gone", "lost"}, feedsInStore(), "%s: no feed is added or removed", name)
	}

	// A feed edited after the preview makes the token stale.
	store, err := openManagementStore(ctx, cfg.Database.ManagementFile)
	require.NoError(t, err)
	require.NoError(t, store.SaveManagement(ctx, mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "lost", Settings: "url = \"https://www.youtube.com/channel/LOST2\"\n"}}}))
	require.NoError(t, store.Close())
	out.Reset()
	assert.Equal(t, 1, runReimport(ctx, path, true, safeguard.Request{Token: token, Confirm: "2"}, &out))
	assert.Contains(t, out.String(), "changed since the preview")

	out.Reset()
	require.Equal(t, 0, runReimport(ctx, path, false, safeguard.Request{}, &out))
	token = removalToken(t, out.String())
	// Two applies of one preview race: one removes the feeds, the other finds its plan stale.
	var wg sync.WaitGroup
	outs := [2]bytes.Buffer{}
	codes := [2]int{}
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = runReimport(ctx, path, true, safeguard.Request{Token: token, Confirm: "2"}, &outs[i])
		}()
	}
	wg.Wait()
	assert.ElementsMatch(t, []int{0, 1}, codes[:], "%s\n%s", outs[0].String(), outs[1].String())
	assert.Contains(t, outs[0].String()+outs[1].String(), "Applied.")
	assert.ElementsMatch(t, []string{"show", "new"}, feedsInStore(), "additions apply and exactly the previewed feeds are removed")

	out.Reset()
	assert.Equal(t, 1, runReimport(ctx, path, true, safeguard.Request{Token: token, Confirm: "2"}, &out), "nothing is left to remove")
	out.Reset()
	assert.Equal(t, 0, runReimport(ctx, path, true, safeguard.Request{}, &out))
	assert.Contains(t, out.String(), "Nothing to apply.")
}
