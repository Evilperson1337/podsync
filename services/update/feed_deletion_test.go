package update

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// readTree returns every file under root by its slash name, with its bytes.
func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		files[filepath.ToSlash(rel)] = string(data)
		return err
	}))
	return files
}

// The neighbour's ID starts with the deleted feed's ID, so a prefix match that forgot the
// separator would take its files too.
func TestDeleteFeedDataRemovesOnlyThatFeed(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	neighbour := &feed.Config{ID: "showcase", URL: "https://youtube.com/channel/showcase", Format: model.FormatAudio, PageSize: 10}
	f.manager.feeds["showcase"] = neighbour
	require.NoError(t, f.manager.db.AddFeed(ctx, "showcase", &model.Feed{ID: "showcase", Title: "Showcase", Format: model.FormatAudio, Episodes: []*model.Episode{
		{ID: "n-1", Title: "Neighbour", VideoURL: "https://example.com/n1", PubDate: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Status: model.EpisodePublished, Size: 5},
	}}))
	_, err := f.storage.Create(ctx, "showcase/n-1.mp3", strings.NewReader("neighbour-media"))
	require.NoError(t, err)
	require.NoError(t, f.manager.buildXML(ctx, neighbour))
	_, err = f.storage.Create(ctx, "show/signatures/rules.json", strings.NewReader("{}"))
	require.NoError(t, err)

	data, err := f.manager.FeedData(ctx, "show")
	require.NoError(t, err)
	names := make([]string, 0, len(data.Files))
	for _, file := range data.Files {
		names = append(names, file.Name)
	}
	assert.Equal(t, []string{"show.xml", "show/good-1.mp3", "show/good-2.mp3", "show/signatures/rules.json"}, names)
	assert.Equal(t, 3, data.Episodes)
	assert.Positive(t, data.Bytes)

	before := readTree(t, f.storage.RootDir())
	neighbourBefore := map[string]string{}
	for name, content := range before {
		if !feedObject("show", name) {
			neighbourBefore[name] = content
		}
	}
	require.Contains(t, neighbourBefore, "showcase.xml")
	require.Contains(t, neighbourBefore, "showcase/n-1.mp3")

	require.NoError(t, f.manager.DeleteFeedData(ctx, "show"))
	assert.Equal(t, neighbourBefore, readTree(t, f.storage.RootDir()), "only the deleted feed's files are gone; the neighbour's bytes are unchanged")
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show"))
	assert.True(t, os.IsNotExist(err), "the emptied feed folder is removed")
	data, err = f.manager.FeedData(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, data.Files)
	assert.Zero(t, data.Episodes)
	neighbourData, err := f.manager.FeedData(ctx, "showcase")
	require.NoError(t, err)
	assert.Equal(t, 1, neighbourData.Episodes, "the neighbour's episode records stay")

	require.NoError(t, f.manager.DeleteFeedData(ctx, "show"), "running it again changes nothing and succeeds")
}

// A stop partway leaves some files; running the deletion again removes the rest.
func TestDeleteFeedDataFinishesAfterAStopPartway(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	require.NoError(t, f.storage.Delete(ctx, "show.xml"))
	require.NoError(t, f.storage.Delete(ctx, "show/good-1.mp3"))
	require.NoError(t, f.manager.DeleteFeedData(ctx, "show"))
	assert.Empty(t, readTree(t, f.storage.RootDir()))
	data, err := f.manager.FeedData(ctx, "show")
	require.NoError(t, err)
	assert.Zero(t, data.Episodes)
}

func TestDeleteFeedDataRefusesUnknownObjectsBeforeChangingAnything(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	_, err := f.storage.Create(ctx, "show/unclassified.bin", strings.NewReader("mystery"))
	require.NoError(t, err)
	before := readTree(t, f.storage.RootDir())

	data, err := f.manager.FeedData(ctx, "show")
	require.NoError(t, err)
	found := false
	for _, finding := range data.Findings {
		if finding.Kind == archive.FindingUnknown && finding.Name == "show/unclassified.bin" {
			found = true
		}
	}
	assert.True(t, found, "FeedData reports the unknown object as a finding")

	err = f.manager.DeleteFeedData(ctx, "show")
	require.ErrorIs(t, err, ErrFeedDataBlocked)
	assert.Equal(t, before, readTree(t, f.storage.RootDir()), "a blocked deletion changes no files")
	episode, err := f.manager.db.GetEpisode(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodePublished, episode.Status, "episode records stay")
}
