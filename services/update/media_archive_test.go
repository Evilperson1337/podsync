package update

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/safeguard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCleanupPreviewMatchesRetentionAndWritesNothing(t *testing.T) {
	f := ledgerFixture(t)
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	before, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err)
	plan, err := f.manager.ArchiveCleanupPreview(t.Context(), "show")
	require.NoError(t, err)
	require.Len(t, plan.Candidates, 1)
	assert.Equal(t, "good-1", plan.Candidates[0].EpisodeID)
	assert.Len(t, plan.Candidates[0].SHA256, 64)
	after, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err)
	assert.Equal(t, before, after)
	_, err = f.manager.ChangeLedgerEpisode(t.Context(), "show", "good-1", "protect", "admin", 0)
	require.NoError(t, err)
	plan, err = f.manager.ArchiveCleanupPreview(t.Context(), "show")
	require.NoError(t, err)
	assert.Empty(t, plan.Candidates)
	require.NoError(t, f.manager.cleanup(t.Context(), f.config))
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err)
}

func TestArchiveCleanupDeletesOnlyTheAcceptedPlan(t *testing.T) {
	f := ledgerFixture(t)
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	media := filepath.Join(f.storage.RootDir(), "show/good-1.mp3")

	refused := errors.New("not confirmed")
	var seen CleanupPreview
	_, err := f.manager.ArchiveCleanup(t.Context(), "show", func(plan CleanupPreview) error { seen = plan; return refused })
	require.ErrorIs(t, err, refused)
	require.Len(t, seen.Candidates, 1)
	_, err = os.Stat(media)
	require.NoError(t, err, "a refused plan deletes nothing")

	result, err := f.manager.ArchiveCleanup(t.Context(), "show", func(plan CleanupPreview) error {
		assert.Equal(t, seen, plan, "the plan carried out is the one shown")
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 1, result.Deleted)
	_, err = os.Stat(media)
	assert.True(t, os.IsNotExist(err), "the accepted candidate's media is deleted")
	episode, err := f.manager.db.GetEpisode(t.Context(), "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeCleaned, episode.Status)

	plan, err := f.manager.ArchiveCleanupPreview(t.Context(), "show")
	require.NoError(t, err)
	assert.Empty(t, plan.Candidates, "nothing is left to clean")
	result, err = f.manager.ArchiveCleanup(t.Context(), "show", func(CleanupPreview) error { return nil })
	require.NoError(t, err, "an empty plan runs and changes nothing")
	assert.Zero(t, result.Deleted)
	_, err = f.manager.ArchiveCleanup(t.Context(), "missing", func(CleanupPreview) error { return nil })
	assert.ErrorIs(t, err, model.ErrNotFound)
}

func findKind(findings []archive.Finding, kind archive.FindingKind, name string) *archive.Finding {
	for i := range findings {
		if findings[i].Kind == kind && (name == "" || findings[i].Name == name) {
			return &findings[i]
		}
	}
	return nil
}

func TestArchiveFindingsStaySeparateFromEpisodeLifecycle(t *testing.T) {
	f := ledgerFixture(t)
	ctx := t.Context()
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	_, err := f.manager.ChangeLedgerEpisode(ctx, "show", "good-1", "protect", "admin", 0)
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(f.storage.RootDir(), "show/good-2.mp3")), "make one expected media object missing")
	_, err = f.storage.Create(ctx, "show/good-1.mp3.tmp-123456", strings.NewReader("partial"))
	require.NoError(t, err)
	_, err = f.storage.Create(ctx, "show/notes.bin", strings.NewReader("unclassified"))
	require.NoError(t, err)

	before := map[string]model.EpisodeStatus{}
	for _, id := range []string{"good-1", "good-2", "broken"} {
		episode, err := f.manager.db.GetEpisode(ctx, "show", id)
		require.NoError(t, err)
		before[id] = episode.Status
	}

	report, err := f.manager.ArchiveReport(ctx, nil)
	require.NoError(t, err)
	assert.NotNil(t, findKind(report.Findings, archive.FindingProtected, "show/good-1.mp3"))
	assert.NotNil(t, findKind(report.Findings, archive.FindingMissing, "show/good-2.mp3"))
	assert.NotNil(t, findKind(report.Findings, archive.FindingStaged, "show/good-1.mp3.tmp-123456"))
	assert.NotNil(t, findKind(report.Findings, archive.FindingUnknown, "show/notes.bin"))
	assert.Equal(t, 2, report.FindingCounts["protected"]+report.FindingCounts["missing"])

	plan, err := f.manager.ArchiveCleanupPreview(ctx, "show")
	require.NoError(t, err)
	assert.NotNil(t, findKind(plan.Findings, archive.FindingProtected, "show/good-1.mp3"))
	assert.NotNil(t, findKind(plan.Findings, archive.FindingMissing, "show/good-2.mp3"))
	assert.NotNil(t, findKind(plan.Findings, archive.FindingStaged, "show/good-1.mp3.tmp-123456"))
	assert.NotNil(t, findKind(plan.Findings, archive.FindingUnknown, "show/notes.bin"))

	for id, status := range before {
		episode, err := f.manager.db.GetEpisode(ctx, "show", id)
		require.NoError(t, err)
		assert.Equal(t, status, episode.Status, "finding classification must not change episode %s", id)
	}
}

func TestArchivedFeedSkipsAutomaticRetentionCleanup(t *testing.T) {
	f := ledgerFixture(t)
	ctx := t.Context()
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	f.manager.SetLifecycleReader(f.history)
	media := filepath.Join(f.storage.RootDir(), "show/good-1.mp3")
	state, err := f.history.FeedLifecycle(ctx, "show")
	require.NoError(t, err)
	archived, err := f.history.ApplyFeedAction(ctx, "show", state.Revision, mgmtstore.ActionArchive)
	require.NoError(t, err)
	require.NoError(t, f.manager.cleanup(ctx, f.config))
	_, err = os.Stat(media)
	require.NoError(t, err, "automatic cleanup is frozen while the feed is archived")
	episode, err := f.manager.db.GetEpisode(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodePublished, episode.Status)

	_, err = f.history.ApplyFeedAction(ctx, "show", archived.Revision, mgmtstore.ActionResume)
	require.NoError(t, err)
	require.NoError(t, f.manager.cleanup(ctx, f.config))
	_, err = os.Stat(media)
	assert.True(t, os.IsNotExist(err), "resuming restores automatic cleanup")
}

func TestCleanupReportsMissingMediaWithoutChangingStatus(t *testing.T) {
	f := ledgerFixture(t)
	ctx := t.Context()
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	require.NoError(t, os.Remove(filepath.Join(f.storage.RootDir(), "show/good-1.mp3")))
	plan, err := f.manager.ArchiveCleanupPreview(ctx, "show")
	require.NoError(t, err)
	require.Len(t, plan.Candidates, 1)
	assert.True(t, plan.Candidates[0].Missing)
	assert.NotNil(t, findKind(plan.Findings, archive.FindingMissing, "show/good-1.mp3"))
	episode, err := f.manager.db.GetEpisode(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodePublished, episode.Status, "a missing finding is not a new episode lifecycle state")
}

func TestCleanupSkipsSharedObjectsAndLeavesThem(t *testing.T) {
	f := ledgerFixture(t)
	ctx := t.Context()
	f.config.Clean = &feed.Cleanup{KeepLast: 2}
	old := time.Date(2026, 2, 20, 12, 0, 0, 0, time.UTC)
	require.NoError(t, f.manager.db.AddFeed(ctx, "show", &model.Feed{ID: "show", Title: "Show", Format: model.FormatAudio, Episodes: []*model.Episode{
		{ID: "inner/old", Title: "Shared old", VideoURL: "https://example.com/shared", PubDate: old, Status: model.EpisodePublished, Size: 6},
	}}))
	nested := &feed.Config{ID: "show/inner", URL: "https://youtube.com/channel/inner", Format: model.FormatAudio, PageSize: 10}
	f.manager.feeds["show/inner"] = nested
	require.NoError(t, f.manager.db.AddFeed(ctx, "show/inner", &model.Feed{ID: "show/inner", Title: "Inner", Format: model.FormatAudio, Episodes: []*model.Episode{
		{ID: "old", Title: "Shared old from inner", VideoURL: "https://example.com/shared-inner", PubDate: old, Status: model.EpisodePublished, Size: 6},
	}}))
	sharedName := "show/inner/old.mp3"
	_, err := f.storage.Create(ctx, sharedName, strings.NewReader("shared"))
	require.NoError(t, err)

	plan, err := f.manager.ArchiveCleanupPreview(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, plan.Candidates, "a shared candidate is blocked from cleanup")
	shared := findKind(plan.Findings, archive.FindingShared, sharedName)
	require.NotNil(t, shared)
	assert.Positive(t, shared.Size)

	require.NoError(t, f.manager.cleanup(ctx, f.config))
	result, err := f.manager.ArchiveCleanup(ctx, "show", func(CleanupPreview) error { return nil })
	require.NoError(t, err)
	assert.Zero(t, result.Deleted)
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), sharedName))
	require.NoError(t, err, "the shared media object stays on disk")
	episode, err := f.manager.db.GetEpisode(ctx, "show", "inner/old")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodePublished, episode.Status)
}

func TestStaleCleanupDryRunIsRefusedAfterProtectionChanges(t *testing.T) {
	f := ledgerFixture(t)
	ctx := t.Context()
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	plan, err := f.manager.ArchiveCleanupPreview(ctx, "show")
	require.NoError(t, err)
	require.Len(t, plan.Candidates, 1)
	oldSeal, err := safeguard.Typed(plan, "show")
	require.NoError(t, err)
	oldRequest := safeguard.Request{Token: oldSeal.Token, Confirm: "show"}

	_, err = f.manager.ChangeLedgerEpisode(ctx, "show", "good-1", "protect", "admin", 0)
	require.NoError(t, err)
	media := filepath.Join(f.storage.RootDir(), "show/good-1.mp3")
	_, err = f.manager.ArchiveCleanup(ctx, "show", func(current CleanupPreview) error {
		seal, err := safeguard.Typed(current, current.FeedID)
		if err != nil {
			return err
		}
		return seal.Check(oldRequest)
	})
	require.ErrorIs(t, err, safeguard.ErrStale)
	_, err = os.Stat(media)
	require.NoError(t, err, "a stale cleanup plan deletes nothing")
	episode, err := f.manager.db.GetEpisode(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodePublished, episode.Status)

	current, err := f.manager.ArchiveCleanupPreview(ctx, "show")
	require.NoError(t, err)
	assert.Empty(t, current.Candidates)
	assert.NotNil(t, findKind(current.Findings, archive.FindingProtected, "show/good-1.mp3"))
	_, err = f.manager.ArchiveCleanup(ctx, "show", func(CleanupPreview) error { return nil })
	require.NoError(t, err)
	_, err = os.Stat(media)
	require.NoError(t, err)
}

func TestStaleCleanupDryRunIsRefusedAfterStagedObjectAppears(t *testing.T) {
	f := ledgerFixture(t)
	ctx := t.Context()
	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	plan, err := f.manager.ArchiveCleanupPreview(ctx, "show")
	require.NoError(t, err)
	require.Len(t, plan.Candidates, 1)
	oldSeal, err := safeguard.Typed(plan, "show")
	require.NoError(t, err)
	oldRequest := safeguard.Request{Token: oldSeal.Token, Confirm: "show"}

	stagedName := "show/good-1.mp3.tmp-987654"
	_, err = f.storage.Create(ctx, stagedName, strings.NewReader("partial upload"))
	require.NoError(t, err)
	_, err = f.manager.ArchiveCleanup(ctx, "show", func(current CleanupPreview) error {
		seal, err := safeguard.Typed(current, current.FeedID)
		if err != nil {
			return err
		}
		return seal.Check(oldRequest)
	})
	require.ErrorIs(t, err, safeguard.ErrStale)
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	require.NoError(t, err, "a stale cleanup plan deletes nothing")

	current, err := f.manager.ArchiveCleanupPreview(ctx, "show")
	require.NoError(t, err)
	require.Len(t, current.Candidates, 1)
	assert.NotNil(t, findKind(current.Findings, archive.FindingStaged, stagedName))
	seal, err := safeguard.Typed(current, "show")
	require.NoError(t, err)
	result, err := f.manager.ArchiveCleanup(ctx, "show", func(CleanupPreview) error {
		return seal.Check(safeguard.Request{Token: seal.Token, Confirm: "show"})
	})
	require.NoError(t, err)
	assert.Equal(t, 1, result.Deleted)
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), stagedName))
	require.NoError(t, err, "staged objects are reported and never deleted by cleanup")
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show/good-1.mp3"))
	assert.True(t, os.IsNotExist(err))
}
