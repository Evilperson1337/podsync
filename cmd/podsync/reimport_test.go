package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunReimportPreviewsThenAppliesAndNeverRemovesAFeed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	content := "[database]\ndir = \"" + filepath.ToSlash(filepath.Join(dir, "db")) + "\"\n\n" + settingsConfig + `
[feeds.gone]
url = "https://www.youtube.com/channel/GONE"
`
	path := writeConfigFile(t, "config.toml", content)

	var out bytes.Buffer
	assert.Equal(t, 0, runReimport(ctx, path, false, &out))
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
	assert.Equal(t, 0, runReimport(ctx, path, false, &out))
	preview := out.String()
	assert.Contains(t, preview, "Add feeds: new")
	assert.Contains(t, preview, "Change feeds.show: page_size")
	assert.Contains(t, preview, "Change global settings: cleanup.keep_last")
	assert.Contains(t, preview, "Feeds missing from the file, kept (1): gone")
	assert.Contains(t, preview, "retire it in Sunset Desk, then delete it there")
	assert.Contains(t, preview, "Nothing was written")

	out.Reset()
	assert.Equal(t, 0, runReimport(ctx, path, true, &out))
	assert.Contains(t, out.String(), "Applied.")

	store, err = openManagementStore(ctx, cfg.Database.ManagementFile)
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	running, err := newManagedConfig(path, store).start(ctx)
	require.NoError(t, err)
	assert.Contains(t, running.Feeds, "new")
	assert.Contains(t, running.Feeds, "gone", "a re-import keeps every feed")
	assert.Equal(t, 3, running.Feeds["show"].PageSize)
	assert.Equal(t, 5, running.Cleanup.KeepLast)

	out.Reset()
	assert.Equal(t, 0, runReimport(ctx, path, true, &out))
	assert.Contains(t, out.String(), "Nothing to apply.")
}
