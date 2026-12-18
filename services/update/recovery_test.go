package update

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
)

type recoveryFixture struct {
	manager    *Manager
	config     *feed.Config
	storage    *fs.Local
	history    *mgmtstore.Store
	downloader *fakeDownloader
}

// newRecoveryFixture is a feed with two published episodes, their media and feed XML, and one
// episode whose download failed.
func newRecoveryFixture(t *testing.T) recoveryFixture {
	t.Helper()
	return newRecoveryFixtureWith(t)
}

func newRecoveryFixtureWith(t *testing.T, extra ...*model.Episode) recoveryFixture {
	t.Helper()
	ctx := context.Background()
	history, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = history.Close() })
	config := &feed.Config{ID: "show", URL: "https://youtube.com/channel/show", Format: model.FormatAudio, PageSize: 10}
	database := newTestDB(t)
	storage := newTestLocalStorage(t)
	day := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	episodes := make([]*model.Episode, 0, 3+len(extra))
	episodes = append(episodes,
		&model.Episode{ID: "good-1", Title: "Good one", VideoURL: "https://example.com/1", PubDate: day, Status: model.EpisodePublished, Size: 5, Duration: 60},
		&model.Episode{ID: "good-2", Title: "Good two", VideoURL: "https://example.com/2", PubDate: day.Add(24 * time.Hour), Status: model.EpisodePublished, Size: 5, Duration: 60,
			Diagnostics: map[string]string{"b": "2", "a": "1"}},
		&model.Episode{ID: "broken", Title: "Broken", VideoURL: "https://example.com/3", PubDate: day.Add(48 * time.Hour), Status: model.EpisodeError,
			LastError: "HTTP Error 503", LastErrorAt: day, RetryCount: 2, FailureCategory: model.FailureCategoryNetwork, ReasonCode: model.ReasonDownloadFailed, Reason: "episode download failed"},
	)
	episodes = append(episodes, extra...)
	require.NoError(t, database.AddFeed(ctx, "show", &model.Feed{ID: "show", Title: "Show", Format: model.FormatAudio, Episodes: episodes}))
	for _, id := range []string{"good-1", "good-2"} {
		_, err := storage.Create(ctx, "show/"+id+".mp3", strings.NewReader("media-"+id))
		require.NoError(t, err)
	}
	downloader := &fakeDownloader{content: map[string]string{"broken": "recovered-media"}}
	manager := &Manager{
		hostname: "https://podsync.test", downloader: downloader, db: database, fs: storage, history: history,
		feeds: map[string]*feed.Config{"show": config},
	}
	require.NoError(t, manager.buildXML(ctx, config))
	return recoveryFixture{manager: manager, config: config, storage: storage, history: history, downloader: downloader}
}

// newCleanedRecoveryFixture adds a cleaned episode with its original metadata and no stored media.
func newCleanedRecoveryFixture(t *testing.T) recoveryFixture {
	t.Helper()
	day := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	cleaned := &model.Episode{
		ID: "cleaned", Title: "Weekly roundup", Subtitle: "Roundup subtitle",
		Description: "Show notes kept through cleanup", Summary: "Roundup summary",
		Link: "https://example.com/cleaned", Author: "Ada Lovelace", Keywords: "weekly,roundup",
		Thumbnail: "https://example.com/cleaned.jpg", VideoURL: "https://example.com/v/cleaned",
		PubDate: day.Add(72 * time.Hour), Duration: 90, Size: 123, Status: model.EpisodeCleaned, Order: "3",
		Season: 2, EpisodeNumber: 4, EpisodeType: "full", MetadataSource: "provider",
		AccessLevel: model.AccessPublic, Diagnostics: map[string]string{"origin": "source"},
	}
	f := newRecoveryFixtureWith(t, cleaned)
	f.downloader.content["cleaned"] = "restored-cleaned-media"
	return f
}

func TestRecoveryPreviewShowsCurrentAndRecoveredStateWithoutWriting(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	before, err := f.manager.db.GetEpisode(ctx, "show", "broken")
	require.NoError(t, err)

	preview, err := f.manager.PreviewRecovery(ctx, "show", "broken")
	require.NoError(t, err)
	assert.Equal(t, "broken", preview.EpisodeID)
	assert.Equal(t, "Broken", preview.Title)
	assert.Equal(t, EpisodeState{Status: "error", ReasonCode: model.ReasonDownloadFailed, Reason: "episode download failed", LastError: "HTTP Error 503", FailureCategory: model.FailureCategoryNetwork, RetryCount: 2}, preview.Current)
	assert.Equal(t, EpisodeState{Status: "published", ReasonCode: "downloaded", Reason: "episode media downloaded successfully", RetryCount: 2}, preview.Recovered)
	assert.Equal(t, []RecoveryArtifact{
		{Kind: RecoveryArtifactMedia, Path: "show/broken.mp3", Change: RecoveryWrite},
		{Kind: RecoveryArtifactFeedXML, Path: "show.xml", Change: RecoveryRebuild},
	}, preview.Artifacts)
	assert.Contains(t, preview.Warning, "No other episode changes")
	assert.Len(t, preview.Token, 64)

	again, err := f.manager.PreviewRecovery(ctx, "show", "broken")
	require.NoError(t, err)
	assert.Equal(t, preview.Token, again.Token, "an unchanged episode previews the same")
	after, err := f.manager.db.GetEpisode(ctx, "show", "broken")
	require.NoError(t, err)
	assert.Equal(t, before, after, "a preview writes nothing")
	assert.Empty(t, f.downloader.called, "a preview downloads nothing")
}

func TestRecoveryPreviewReusesMediaAlreadyInStorage(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	_, err := f.storage.Create(ctx, "show/broken.mp3", strings.NewReader("left-over"))
	require.NoError(t, err)
	preview, err := f.manager.PreviewRecovery(ctx, "show", "broken")
	require.NoError(t, err)
	assert.Equal(t, RecoveryReuse, preview.Artifacts[0].Change)
	assert.Equal(t, model.ReasonAlreadyDownloaded, preview.Recovered.ReasonCode)
}

func TestRecoveryPreviewForACleanedEpisodeShowsCleanedAndPublishedStatesWithoutWriting(t *testing.T) {
	ctx := context.Background()
	f := newCleanedRecoveryFixture(t)
	before, err := f.manager.db.GetEpisode(ctx, "show", "cleaned")
	require.NoError(t, err)

	preview, err := f.manager.PreviewRecovery(ctx, "show", "cleaned")
	require.NoError(t, err)
	assert.Equal(t, "cleaned", preview.EpisodeID)
	assert.Equal(t, "Weekly roundup", preview.Title)
	assert.Equal(t, "cleaned", preview.Current.Status)
	assert.Equal(t, "published", preview.Recovered.Status)
	assert.Equal(t, "downloaded", preview.Recovered.ReasonCode)
	assert.Equal(t, []RecoveryArtifact{
		{Kind: RecoveryArtifactMedia, Path: "show/cleaned.mp3", Change: RecoveryWrite},
		{Kind: RecoveryArtifactFeedXML, Path: "show.xml", Change: RecoveryRebuild},
	}, preview.Artifacts)
	assert.Contains(t, preview.Warning, "cleaned episode again from its source with the feed's current settings")
	assert.Contains(t, preview.Warning, "stays cleaned")
	assert.Contains(t, preview.Warning, "No other episode changes")
	assert.Len(t, preview.Token, 64)

	again, err := f.manager.PreviewRecovery(ctx, "show", "cleaned")
	require.NoError(t, err)
	assert.Equal(t, preview.Token, again.Token, "an unchanged cleaned episode previews the same")
	after, err := f.manager.db.GetEpisode(ctx, "show", "cleaned")
	require.NoError(t, err)
	assert.Equal(t, before, after, "a preview writes nothing")
	assert.Empty(t, f.downloader.called, "a preview downloads nothing")
}

func TestCleanedRecoveryPreviewReusesMediaAlreadyInStorage(t *testing.T) {
	ctx := context.Background()
	f := newCleanedRecoveryFixture(t)
	_, err := f.storage.Create(ctx, "show/cleaned.mp3", strings.NewReader("left-over"))
	require.NoError(t, err)
	preview, err := f.manager.PreviewRecovery(ctx, "show", "cleaned")
	require.NoError(t, err)
	assert.Equal(t, RecoveryReuse, preview.Artifacts[0].Change)
	assert.Equal(t, model.ReasonAlreadyDownloaded, preview.Recovered.ReasonCode)
}

func TestRecoveryIsRefusedForEpisodesThatDidNotFail(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	require.NoError(t, f.manager.db.UpdateEpisode("show", "good-2", func(e *model.Episode) error { e.Status = model.EpisodeNew; return nil }))
	for id, want := range map[string]string{"good-1": "reprocess", "good-2": "only an episode whose download failed or was cleaned"} {
		_, err := f.manager.PreviewRecovery(ctx, "show", id)
		var request *AudioRequestError
		require.ErrorAs(t, err, &request, id)
		assert.Contains(t, request.Message, want, id)
	}
	_, err := f.manager.PreviewRecovery(ctx, "show", "missing")
	require.ErrorIs(t, err, model.ErrNotFound)
	_, err = f.manager.PreviewRecovery(ctx, "nope", "broken")
	require.ErrorIs(t, err, model.ErrNotFound)

	f.config.Filters.NotTitle = "Broken"
	_, err = f.manager.PreviewRecovery(ctx, "show", "broken")
	var request *AudioRequestError
	require.ErrorAs(t, err, &request)
	assert.Contains(t, request.Message, "filters now exclude")
}

func TestCleanedRecoveryIsRefusedWithoutAMediaURLWhenFilteredOrNotEntitled(t *testing.T) {
	ctx := context.Background()
	f := newCleanedRecoveryFixture(t)

	require.NoError(t, f.manager.db.UpdateEpisode("show", "cleaned", func(e *model.Episode) error { e.VideoURL = ""; return nil }))
	_, err := f.manager.PreviewRecovery(ctx, "show", "cleaned")
	var request *AudioRequestError
	require.ErrorAs(t, err, &request)
	assert.Contains(t, request.Message, "no media address")

	require.NoError(t, f.manager.db.UpdateEpisode("show", "cleaned", func(e *model.Episode) error { e.VideoURL = "https://example.com/v/cleaned"; return nil }))
	f.config.Filters.NotTitle = "Weekly roundup"
	_, err = f.manager.PreviewRecovery(ctx, "show", "cleaned")
	require.ErrorAs(t, err, &request)
	assert.Contains(t, request.Message, "filters now exclude")
	f.config.Filters.NotTitle = ""

	f.config.URL = "https://rumble.com/c/Example"
	for _, level := range []model.AccessLevel{model.AccessPremium, ""} {
		require.NoError(t, f.manager.db.UpdateEpisode("show", "cleaned", func(e *model.Episode) error { e.AccessLevel = level; return nil }))
		_, err = f.manager.PreviewRecovery(ctx, "show", "cleaned")
		require.ErrorAs(t, err, &request)
		assert.Contains(t, request.Message, "entitlement")
	}
	assert.Empty(t, f.downloader.called)
}

func TestRecoveryNeedsAFreshPreviewToken(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	preview, err := f.manager.PreviewRecovery(ctx, "show", "broken")
	require.NoError(t, err)

	_, err = f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobRecover, FeedID: "show", EpisodeID: "broken"})
	var request *AudioRequestError
	require.ErrorAs(t, err, &request, "no recovery may run without the preview token")

	require.NoError(t, f.manager.db.UpdateEpisode("show", "broken", func(e *model.Episode) error { e.RetryCount++; return nil }))
	_, err = f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobRecover, FeedID: "show", EpisodeID: "broken", PreviewToken: preview.Token})
	require.ErrorIs(t, err, ErrRecoveryPreviewStale, "the episode changed after the preview")

	preview, err = f.manager.PreviewRecovery(ctx, "show", "broken")
	require.NoError(t, err)
	f.config.Quality = model.QualityLow
	_, err = f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobRecover, FeedID: "show", EpisodeID: "broken", PreviewToken: preview.Token})
	require.ErrorIs(t, err, ErrRecoveryPreviewStale, "the feed's settings changed after the preview")
	assert.Empty(t, f.downloader.called)
}

var feedItem = regexp.MustCompile(`(?s)<item>.*?</item>`)

func TestRecoveryDoesNotBypassProviderAccessChecks(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	f.config.URL = "https://rumble.com/c/Example"
	for _, level := range []model.AccessLevel{model.AccessPremium, ""} {
		require.NoError(t, f.manager.db.UpdateEpisode("show", "broken", func(e *model.Episode) error {
			e.AccessLevel = level
			return nil
		}))
		_, err := f.manager.PreviewRecovery(ctx, "show", "broken")
		var request *AudioRequestError
		require.ErrorAs(t, err, &request)
		assert.Contains(t, request.Message, "entitlement")
	}
	assert.Empty(t, f.downloader.called)
}

// snapshot is everything a recovery must leave alone: each other episode's stored record (Badger
// stores the record's JSON, so this is the stored bytes), its media and its feed XML item.
func snapshot(t *testing.T, f recoveryFixture, except string) map[string][]byte {
	t.Helper()
	ctx := context.Background()
	out := map[string][]byte{}
	require.NoError(t, f.manager.db.WalkEpisodes(ctx, "show", func(e *model.Episode) error {
		if e.ID == except {
			return nil
		}
		row, err := json.Marshal(e)
		require.NoError(t, err)
		out["row/"+e.ID] = row
		media, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show", e.ID+".mp3"))
		if err == nil {
			out["media/"+e.ID] = media
		} else if !os.IsNotExist(err) {
			require.NoError(t, err)
		}
		return nil
	}))
	xml, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	for _, item := range feedItem.FindAll(xml, -1) {
		if !regexp.MustCompile(`<guid[^>]*>` + except + `</guid>`).Match(item) {
			out["item/"+string(regexp.MustCompile(`<guid[^>]*>([^<]*)</guid>`).FindSubmatch(item)[1])] = item
		}
	}
	return out
}

func TestApplyingARecoveryChangesOnlyThatEpisode(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	require.NoError(t, f.manager.db.UpdateEpisode("show", "good-2", func(e *model.Episode) error {
		e.Status = model.EpisodeStored
		return nil
	}))
	feedBefore, err := f.manager.db.GetFeed(ctx, "show")
	require.NoError(t, err)
	others := snapshot(t, f, "broken")
	require.Len(t, others, 6, "two rows, two media files and two feed items")

	preview, err := f.manager.PreviewRecovery(ctx, "show", "broken")
	require.NoError(t, err)
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobRecover, FeedID: "show", EpisodeID: "broken", PreviewToken: preview.Token})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)
	require.Equal(t, SignatureJobDone, job.State, job.Error)
	require.Len(t, job.Results, 1)
	assert.True(t, job.Results[0].Applied)

	assert.Equal(t, others, snapshot(t, f, "broken"), "other episodes' rows, media and feed items are unchanged")
	assert.Equal(t, []string{"broken"}, f.downloader.called, "only the recovered episode is downloaded")
	feedAfter, err := f.manager.db.GetFeed(ctx, "show")
	require.NoError(t, err)
	feedBefore.Episodes, feedAfter.Episodes = nil, nil
	assert.Equal(t, feedBefore, feedAfter, "the feed record is unchanged")

	recovered, err := f.manager.db.GetEpisode(ctx, "show", "broken")
	require.NoError(t, err)
	assert.Equal(t, preview.Recovered, EpisodeState{Status: string(recovered.Status), ReasonCode: recovered.ReasonCode, Reason: recovered.Reason,
		LastError: recovered.LastError, FailureCategory: recovered.FailureCategory, RetryCount: recovered.RetryCount}, "the episode ends as the preview said")
	assertFileContents(t, filepath.Join(f.storage.RootDir(), "show", "broken.mp3"), "recovered-media")
	xml, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	assert.Contains(t, string(xml), "broken.mp3", "the feed now lists the recovered episode")

	decisions, err := f.history.EpisodeDecisions(ctx, "show", "broken")
	require.NoError(t, err)
	require.Len(t, decisions, 2)
	assert.Equal(t, "downloaded", decisions[0].ReasonCode)
	events, err := f.history.ExecutionHistory(ctx, decisions[0].ExecutionID)
	require.NoError(t, err)
	require.Len(t, events, 2, "the recovery is its own execution")
	assert.Equal(t, "episode recovery", events[0].Detail)
	assert.Equal(t, "succeeded", events[1].Event)
}

func TestCleanupThenRecoveryOfACleanedEpisodePreservesMetadataHistoryAndStableID(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	f.downloader.content["good-1"] = "restored-one"
	require.NoError(t, f.manager.db.UpdateEpisode("show", "good-1", func(e *model.Episode) error {
		e.Subtitle = "Original subtitle"
		e.Description = "Restored show notes"
		e.Summary = "Original summary"
		e.Link = "https://example.com/episodes/1"
		e.Author = "Ada Lovelace"
		e.Keywords = "cleanup,recovery"
		e.Thumbnail = "https://example.com/1.jpg"
		e.Season = 1
		e.EpisodeNumber = 2
		e.EpisodeType = "full"
		e.MetadataSource = "provider"
		e.Diagnostics = map[string]string{"origin": "source"}
		return nil
	}))
	original, err := f.manager.db.GetEpisode(ctx, "show", "good-1")
	require.NoError(t, err)
	require.NoError(t, f.manager.recordEpisodeDecision(ctx, "show", original, "cleaned", "episode media removed by cleanup", model.DecisionSourceConfiguration, nil))
	historyBefore, err := f.history.EpisodeDecisions(ctx, "show", "good-1")
	require.NoError(t, err)
	require.Len(t, historyBefore, 1)
	priorExecution := historyBefore[0].ExecutionID

	f.config.Clean = &feed.Cleanup{KeepLast: 1}
	require.NoError(t, f.manager.cleanup(ctx, f.config))
	require.NoError(t, f.manager.buildXML(ctx, f.config))
	_, err = os.Stat(filepath.Join(f.storage.RootDir(), "show", "good-1.mp3"))
	assert.True(t, os.IsNotExist(err))

	cleaned, err := f.manager.db.GetEpisode(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeCleaned, cleaned.Status)
	assert.Equal(t, "good-1", cleaned.ID)
	assert.Equal(t, original.Title, cleaned.Title)
	assert.Equal(t, original.Description, cleaned.Description)
	assert.Equal(t, original.Subtitle, cleaned.Subtitle)
	assert.Equal(t, original.Summary, cleaned.Summary)
	assert.Equal(t, original.Author, cleaned.Author)
	assert.Equal(t, original.Keywords, cleaned.Keywords)
	assert.Equal(t, original.MetadataSource, cleaned.MetadataSource)
	assert.Equal(t, map[string]string{"origin": "source"}, cleaned.Diagnostics)

	historyAfterCleanup, err := f.history.EpisodeDecisions(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, historyBefore, historyAfterCleanup, "cleanup preserves the episode's decision history")

	others := snapshot(t, f, "good-1")
	assert.Len(t, others, 4, "other episodes' rows, media and feed items")
	feedBefore, err := f.manager.db.GetFeed(ctx, "show")
	require.NoError(t, err)

	preview, err := f.manager.PreviewRecovery(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, "cleaned", preview.Current.Status)
	assert.Equal(t, "published", preview.Recovered.Status)
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobRecover, FeedID: "show", EpisodeID: "good-1", PreviewToken: preview.Token})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)
	require.Equal(t, SignatureJobDone, job.State, job.Error)
	require.Len(t, job.Results, 1)
	assert.True(t, job.Results[0].Applied)

	assert.Equal(t, others, snapshot(t, f, "good-1"), "other episodes' rows, media and feed items are unchanged")
	assert.Equal(t, []string{"good-1"}, f.downloader.called, "only the recovered episode is downloaded")
	feedAfter, err := f.manager.db.GetFeed(ctx, "show")
	require.NoError(t, err)
	feedBefore.Episodes, feedAfter.Episodes = nil, nil
	assert.Equal(t, feedBefore, feedAfter, "the feed record is unchanged")

	recovered, err := f.manager.db.GetEpisode(ctx, "show", "good-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodePublished, recovered.Status)
	assert.Equal(t, "good-1", recovered.ID, "the stable ID is kept")
	assert.Equal(t, original.Title, recovered.Title)
	assert.Equal(t, original.Subtitle, recovered.Subtitle)
	assert.Equal(t, original.Description, recovered.Description)
	assert.Equal(t, original.Summary, recovered.Summary)
	assert.Equal(t, original.Link, recovered.Link)
	assert.Equal(t, original.Author, recovered.Author)
	assert.Equal(t, original.Keywords, recovered.Keywords)
	assert.Equal(t, original.Thumbnail, recovered.Thumbnail)
	assert.Equal(t, original.VideoURL, recovered.VideoURL)
	assert.Equal(t, original.PubDate, recovered.PubDate)
	assert.Equal(t, original.Order, recovered.Order)
	assert.Equal(t, original.Season, recovered.Season)
	assert.Equal(t, original.EpisodeNumber, recovered.EpisodeNumber)
	assert.Equal(t, original.EpisodeType, recovered.EpisodeType)
	assert.Equal(t, original.MetadataSource, recovered.MetadataSource)
	assert.Equal(t, "show/good-1.mp3", recovered.Diagnostics["media_path"])
	assertFileContents(t, filepath.Join(f.storage.RootDir(), "show", "good-1.mp3"), "restored-one")

	xml, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	assert.Contains(t, string(xml), "<guid>good-1</guid>", "the RSS GUID is the stable episode ID")
	assert.Contains(t, string(xml), "Good one")
	assert.Contains(t, string(xml), "Restored show notes")
	assert.Contains(t, string(xml), "good-1.mp3")

	decisions, err := f.history.EpisodeDecisions(ctx, "show", "good-1")
	require.NoError(t, err)
	for _, decision := range decisions {
		assert.Equal(t, "good-1", decision.EpisodeID, "every history record uses the stable ID")
	}
	var priorFound, downloadedFound bool
	for _, decision := range decisions {
		if decision.ExecutionID == priorExecution && decision.ReasonCode == "cleaned" {
			priorFound = true
		}
		if decision.ReasonCode == "downloaded" {
			downloadedFound = true
			events, err := f.history.ExecutionHistory(ctx, decision.ExecutionID)
			require.NoError(t, err)
			require.Len(t, events, 2, "the recovery is its own execution")
			assert.Equal(t, "episode recovery", events[0].Detail)
			assert.Equal(t, "succeeded", events[1].Event)
		}
	}
	assert.True(t, priorFound, "the earlier history record is kept")
	assert.True(t, downloadedFound, "the recovery decision is recorded")
}

func TestAFailedRecoveryOfACleanedEpisodeKeepsItCleanedAndRecordsTheAttempt(t *testing.T) {
	ctx := context.Background()
	f := newCleanedRecoveryFixture(t)
	f.downloader.failures = map[string]error{"cleaned": errors.New("still unavailable")}
	before, err := f.manager.db.GetEpisode(ctx, "show", "cleaned")
	require.NoError(t, err)
	others := snapshot(t, f, "cleaned")
	feedBefore, err := f.manager.db.GetFeed(ctx, "show")
	require.NoError(t, err)

	preview, err := f.manager.PreviewRecovery(ctx, "show", "cleaned")
	require.NoError(t, err)
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobRecover, FeedID: "show", EpisodeID: "cleaned", PreviewToken: preview.Token})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)
	assert.Equal(t, SignatureJobFailed, job.State)
	assert.Contains(t, job.Error, "still unavailable")

	stored, err := f.manager.db.GetEpisode(ctx, "show", "cleaned")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeCleaned, stored.Status, "a failed recovery keeps a cleaned episode cleaned")
	assert.Contains(t, stored.LastError, "still unavailable")
	assert.Equal(t, 1, stored.RetryCount)
	assert.Equal(t, model.ReasonDownloadFailed, stored.ReasonCode)
	assert.Equal(t, before.Title, stored.Title)
	assert.Equal(t, before.Description, stored.Description)
	assert.Equal(t, before.ID, stored.ID)
	assert.Equal(t, others, snapshot(t, f, "cleaned"))
	feedAfter, err := f.manager.db.GetFeed(ctx, "show")
	require.NoError(t, err)
	feedBefore.Episodes, feedAfter.Episodes = nil, nil
	assert.Equal(t, feedBefore, feedAfter, "a failed recovery does not mark the feed failed")

	decisions, err := f.history.EpisodeDecisions(ctx, "show", "cleaned")
	require.NoError(t, err)
	require.Len(t, decisions, 2)
	assert.Equal(t, model.ReasonDownloadFailed, decisions[0].ReasonCode)
	for _, decision := range decisions {
		assert.Equal(t, "cleaned", decision.EpisodeID)
	}
	events, err := f.history.EpisodeExecutionEvents(ctx, "show", "cleaned")
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "failed", events[1].Event)
	assert.Equal(t, "episode recovery failed", events[1].Detail)
}

func TestAFailedRecoveryLeavesTheEpisodeFailedAndRecordsTheAttempt(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	f.downloader.failures = map[string]error{"broken": errors.New("still unavailable")}
	others := snapshot(t, f, "broken")
	feedBefore, err := f.manager.db.GetFeed(ctx, "show")
	require.NoError(t, err)

	preview, err := f.manager.PreviewRecovery(ctx, "show", "broken")
	require.NoError(t, err)
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobRecover, FeedID: "show", EpisodeID: "broken", PreviewToken: preview.Token})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)
	assert.Equal(t, SignatureJobFailed, job.State)
	assert.Contains(t, job.Error, "still unavailable")

	stored, err := f.manager.db.GetEpisode(ctx, "show", "broken")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeError, stored.Status)
	assert.Equal(t, 3, stored.RetryCount)
	assert.Equal(t, others, snapshot(t, f, "broken"))
	feedAfter, err := f.manager.db.GetFeed(ctx, "show")
	require.NoError(t, err)
	feedBefore.Episodes, feedAfter.Episodes = nil, nil
	assert.Equal(t, feedBefore, feedAfter, "a failed recovery does not mark the feed failed")

	events, err := f.history.EpisodeExecutionEvents(ctx, "show", "broken")
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "failed", events[1].Event)
	assert.Equal(t, "episode recovery failed", events[1].Detail)
}
