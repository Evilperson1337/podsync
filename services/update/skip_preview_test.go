package update

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/audiosig"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

func TestSkipPreviewUsesConfiguredRuleChecks(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	f.feed.SignatureRules = []SignatureRule{removeClip}

	// Before any check, the rule is listed as unchecked and nothing is removed.
	preview, err := f.manager.SkipPreview(context.Background(), "show", "with")
	require.NoError(t, err)
	require.Len(t, preview.Rules, 1)
	assert.False(t, preview.Rules[0].Checked)
	assert.Empty(t, preview.Segments)
	assert.False(t, preview.SponsorBlock.Enabled)
	assert.True(t, preview.MediaAvailable)

	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobCheck, FeedID: "show", EpisodeID: "with", Rule: removeClip})
	require.NoError(t, err)
	require.Equal(t, SignatureJobDone, waitForJob(t, f.manager, job.ID).State)

	preview, err = f.manager.SkipPreview(context.Background(), "show", "with")
	require.NoError(t, err)
	require.Len(t, preview.Segments, 1)
	segment := preview.Segments[0]
	assert.Equal(t, skipSourceSignature, segment.Source)
	assert.Equal(t, SkipActionRemove, segment.Action, "the rule is configured, so downloads remove the clip")
	assert.InDelta(t, 20, segment.Start, 0.5)
	require.NotNil(t, segment.Confidence)
	assert.True(t, preview.Rules[0].Checked)
	assert.Equal(t, 1, preview.Rules[0].Matches)
	assert.InDelta(t, 60, preview.Duration, 1)
	assert.InDelta(t, 3, preview.RemoveSeconds, 0.5)
	assert.InDelta(t, preview.Duration-preview.RemoveSeconds, preview.FinalSeconds, 0.01)
}

func TestSkipPreviewKeepsAdHocChecks(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})

	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobCheck, FeedID: "show", EpisodeID: "with", Rule: removeClip})
	require.NoError(t, err)
	require.Equal(t, SignatureJobDone, waitForJob(t, f.manager, job.ID).State)

	preview, err := f.manager.SkipPreview(context.Background(), "show", "with")
	require.NoError(t, err)
	require.Len(t, preview.Segments, 1)
	assert.Equal(t, SkipActionKeep, preview.Segments[0].Action, "a rule outside the configuration is only reported")
	assert.Zero(t, preview.RemoveSeconds)
	assert.Contains(t, preview.Segments[0].Reason, "not in this feed's configuration")
}

func TestSkipPreviewUnknownTargets(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	_, err := f.manager.SkipPreview(context.Background(), "nope", "with")
	assert.ErrorIs(t, err, model.ErrNotFound)
	_, err = f.manager.SkipPreview(context.Background(), "show", "nope")
	assert.Error(t, err)
}

func TestEpisodeWaveform(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	waveform, err := f.manager.EpisodeWaveform(context.Background(), "show", "with")
	require.NoError(t, err)
	assert.InDelta(t, 60, waveform.Duration, 1.5)
	assert.NotEmpty(t, waveform.Peaks)
	assert.LessOrEqual(t, len(waveform.Peaks), waveformMaxPoints)
	var loudest float64
	for _, peak := range waveform.Peaks {
		assert.GreaterOrEqual(t, peak, 0.0)
		assert.LessOrEqual(t, peak, 1.0)
		if peak > loudest {
			loudest = peak
		}
	}
	assert.Greater(t, loudest, 0.0)

	_, err = f.manager.EpisodeWaveform(context.Background(), "show", "pending")
	assert.ErrorIs(t, err, model.ErrNotFound, "an episode with no stored media has no waveform")
}

func TestTrimEpisodeWithRecordDescribesWhatWasCut(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	f.feed.SignatureRules = []SignatureRule{removeClip}
	source, err := os.Open(filepath.Join(f.storage.RootDir(), "show", "with.mp3"))
	require.NoError(t, err)
	defer source.Close()

	reader, cleanup, record, err := f.manager.trimEpisodeWithRecord(context.Background(), f.feed, &model.Episode{ID: "with"}, source)
	require.NoError(t, err)
	if cleanup != nil {
		defer cleanup()
	}
	require.NotNil(t, reader)
	require.NotNil(t, record)
	assert.True(t, record.Applied)
	assert.InDelta(t, 60, record.OriginalSeconds, 1)
	assert.InDelta(t, 57, record.FinalSeconds, 1)
	require.Len(t, record.Segments, 1)
	assert.True(t, record.Segments[0].Removed)
	require.Len(t, record.Sources, 1)
	assert.Equal(t, 1, record.Sources[0].Found)
}

func TestTrimEpisodeWithRecordWhenNothingMatches(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	f.feed.SignatureRules = []SignatureRule{removeClip}
	source, err := os.Open(filepath.Join(f.storage.RootDir(), "show", "without.mp3"))
	require.NoError(t, err)
	defer source.Close()

	_, cleanup, record, err := f.manager.trimEpisodeWithRecord(context.Background(), f.feed, &model.Episode{ID: "without"}, source)
	require.NoError(t, err)
	if cleanup != nil {
		defer cleanup()
	}
	require.NotNil(t, record)
	assert.False(t, record.Applied)
	assert.Empty(t, record.Segments)
	assert.Equal(t, record.OriginalSeconds, record.FinalSeconds)
	require.Len(t, record.Sources, 1)
	assert.Zero(t, record.Sources[0].Found)
}

func TestSkipPreviewUsesRecordedTrim(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	f.feed.SignatureRules = []SignatureRule{removeClip}
	confidence := 0.93
	require.NoError(t, f.manager.db.UpdateEpisode("show", "with", func(e *model.Episode) error {
		e.Duration = 57 // the stored (trimmed) duration
		e.Trim = &model.TrimRecord{
			At: time.Now().UTC(), OriginalSeconds: 60, FinalSeconds: 57, Applied: true,
			Sources:  []model.TrimSource{{Source: "signature", State: "ok", Message: "clip.wav", Found: 1}},
			Segments: []model.TrimSegment{{Source: "signature", Category: "clip.wav", Start: 20, End: 23, Confidence: &confidence, Removed: true}},
		}
		return nil
	}))

	preview, err := f.manager.SkipPreview(context.Background(), "show", "with")
	require.NoError(t, err)
	assert.InDelta(t, 60, preview.Duration, 0.01, "the timeline uses the original recording's length")
	require.Len(t, preview.Segments, 1, "no check has run, yet the recorded match is shown")
	assert.Equal(t, SkipActionRemove, preview.Segments[0].Action)
	assert.InDelta(t, 57, preview.FinalSeconds, 0.5)
	require.NotNil(t, preview.Recorded)
	assert.True(t, preview.Recorded.Applied)
	require.Len(t, preview.Rules, 1)
	assert.True(t, preview.Rules[0].Checked)
}

func TestSilenceCuts(t *testing.T) {
	cuts := silenceCuts([]audiosig.SilentRange{
		{Start: 10 * time.Second, End: 20 * time.Second},                      // 10s -> cut 9s
		{Start: 30 * time.Second, End: 31 * time.Second},                      // keeps 0.5s each side: nothing left
		{Start: 40 * time.Second, End: 41*time.Second + 600*time.Millisecond}, // leaves 0.6s
	}, 500*time.Millisecond)
	require.Len(t, cuts, 2)
	assert.Equal(t, timeRange{start: 10500 * time.Millisecond, end: 19500 * time.Millisecond}, cuts[0])
	assert.Equal(t, timeRange{start: 40500 * time.Millisecond, end: 41100 * time.Millisecond}, cuts[1])
}

func TestTrimEpisodeShortensSilence(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	f.feed.Silence = feed.SilenceTrim{Enabled: true, MinSeconds: 3}
	path := filepath.Join(t.TempDir(), "gap.mp3")
	ffmpegRun(t,
		"-f", "lavfi", "-i", "sine=frequency=440:duration=5:sample_rate=22050",
		"-f", "lavfi", "-i", "anullsrc=r=22050:cl=mono:d=8",
		"-f", "lavfi", "-i", "sine=frequency=330:duration=5:sample_rate=22050",
		"-filter_complex", "[0:a][1:a][2:a]concat=n=3:v=0:a=1[o]", "-map", "[o]", "-c:a", "libmp3lame", "-q:a", "4", path)
	source, err := os.Open(path)
	require.NoError(t, err)
	defer source.Close()

	_, cleanup, record, err := f.manager.trimEpisodeWithRecord(context.Background(), f.feed, &model.Episode{ID: "gap"}, source)
	require.NoError(t, err)
	if cleanup != nil {
		defer cleanup()
	}
	require.NotNil(t, record)
	assert.True(t, record.Applied)
	assert.InDelta(t, 18, record.OriginalSeconds, 1)
	assert.InDelta(t, 11, record.FinalSeconds, 1, "8s of silence shortened to 1s of kept padding")
	require.Len(t, record.Segments, 1)
	assert.Equal(t, "silence", record.Segments[0].Source)
	assert.True(t, record.Segments[0].Removed)
	assert.Equal(t, "silence", record.Sources[0].Source)
	assert.Equal(t, 1, record.Sources[0].Found)
}

func TestReprocessUsesCurrentSettings(t *testing.T) {
	original := filepath.Join(t.TempDir(), "original.mp3")
	writeEpisodeAudio(t, original, 60, 20)
	downloader := &fileDownloader{source: original}
	f := newSignatureJobFixture(t, downloader)
	f.feed.SignatureRules = []SignatureRule{removeClip}

	preview, err := f.manager.PreviewReprocess(context.Background(), "show", "with")
	require.NoError(t, err)
	require.Len(t, preview.Episodes, 1)
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobReprocess, FeedID: "show", EpisodeID: "with", PreviewToken: preview.Token})
	require.NoError(t, err, "a reprocess needs no extra rule")
	job = waitForJob(t, f.manager, job.ID)
	require.Equal(t, SignatureJobDone, job.State, job.Error)
	require.Len(t, job.Results, 1)
	assert.True(t, job.Results[0].Applied)

	episode, err := f.manager.db.GetEpisode(context.Background(), "show", "with")
	require.NoError(t, err)
	assert.Equal(t, "reprocessed", episode.ReasonCode)
	require.NotNil(t, episode.Trim)
	assert.True(t, episode.Trim.Applied)
	assert.InDelta(t, 3, episode.Trim.OriginalSeconds-episode.Trim.FinalSeconds, 1)

	_, err = f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobReprocess, FeedID: "show", EpisodeID: "pending"})
	assert.Error(t, err, "an episode that was never downloaded cannot be reprocessed")
}

func TestFeedReprocessRunsOnlyThePreviewedDownloadedEpisodes(t *testing.T) {
	original := filepath.Join(t.TempDir(), "original.mp3")
	writeEpisodeAudio(t, original, 60, 20)
	f := newSignatureJobFixture(t, &fileDownloader{source: original})
	f.feed.SignatureRules = []SignatureRule{removeClip}
	preview, err := f.manager.PreviewReprocess(context.Background(), "show", "")
	require.NoError(t, err)
	require.Len(t, preview.Episodes, 2)
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobReprocessFeed, FeedID: "show", PreviewToken: preview.Token})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)
	require.Equal(t, SignatureJobDone, job.State, job.Error)
	assert.Equal(t, 2, job.Total)
	assert.Equal(t, 2, job.Completed)
	require.Len(t, job.Results, 2)
	for _, result := range job.Results {
		assert.True(t, result.Applied)
		assert.NotEqual(t, "pending", result.EpisodeID)
	}
	uiEpisode, err := f.manager.db.GetEpisode(context.Background(), "show", "pending")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeNew, uiEpisode.Status)
}
