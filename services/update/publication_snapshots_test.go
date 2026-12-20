package update

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/model"
)

func TestTargetedPublicationRebuildSnapshotsOnlyTheChosenFeed(t *testing.T) {
	f := newRecoveryFixture(t)
	ctx := t.Context()
	f.manager.SetPublicationSnapshots(f.history)
	second := &feed.Config{ID: "second", Format: model.FormatAudio, OPML: true}
	f.manager.feeds["second"] = second
	require.NoError(t, f.manager.db.AddFeed(ctx, "second", &model.Feed{ID: "second", Title: "Other feed"}))
	require.NoError(t, f.manager.RebuildPublication(ctx, "second"))
	before, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "second.xml"))
	require.NoError(t, err)
	require.NoError(t, f.manager.BuildOPMLNow(ctx))
	opmlBefore, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "podsync.opml"))
	require.NoError(t, err)
	require.NoError(t, f.manager.RebuildPublication(ctx, "show"))
	items, err := f.history.PublicationSnapshots(ctx, "show", "rss")
	require.NoError(t, err)
	require.Len(t, items, 1)
	snapshot, err := f.history.PublicationSnapshot(ctx, items[0].ID)
	require.NoError(t, err)
	published, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	assert.Equal(t, string(published), snapshot.Content)
	assert.Equal(t, "published", snapshot.State)
	other, err := f.history.PublicationSnapshots(ctx, "second", "rss")
	require.NoError(t, err)
	require.Len(t, other, 1)
	after, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "second.xml"))
	require.NoError(t, err)
	assert.Equal(t, before, after)
	opmlAfter, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "podsync.opml"))
	require.NoError(t, err)
	assert.Equal(t, opmlBefore, opmlAfter)
}

func TestFailedPublicationIsNotLabelledPublished(t *testing.T) {
	f := newRecoveryFixture(t)
	f.manager.SetPublicationSnapshots(f.history)
	f.manager.publicationService().publisher = fs.NewPublisher(ledgerPublicationFailure{f.storage})
	require.Error(t, f.manager.RebuildPublication(t.Context(), "show"))
	items, err := f.history.PublicationSnapshots(t.Context(), "show", "rss")
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "failed", items[0].State)
}
