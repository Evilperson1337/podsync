package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/audiobookshelf"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/ytdl"
)

// jobSignatureExpr is a distinctive 3 second clip: an amplitude-modulated tone with a late overtone.
const jobSignatureExpr = "0.8*sin(2*PI*440*t)*abs(sin(2*PI*1.3*t))+0.4*sin(2*PI*1250*t)*gt(t,1.7)"

func requireMediaTools(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
}

func ffmpegRun(t *testing.T, args ...string) {
	t.Helper()
	output, err := exec.Command("ffmpeg", append([]string{"-y", "-v", "error", "-nostdin"}, args...)...).CombinedOutput()
	require.NoError(t, err, string(output))
}

// writeEpisodeAudio renders seconds of pink noise as MP3 at path, with the signature clip inserted
// at signatureAt when it is non-negative.
func writeEpisodeAudio(t *testing.T, path string, seconds float64, signatureAt float64) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	noise := func(d float64, seed int) []string {
		return []string{"-f", "lavfi", "-i", fmt.Sprintf("anoisesrc=c=pink:a=0.05:r=22050:d=%g:seed=%d", d, seed)}
	}
	if signatureAt < 0 {
		ffmpegRun(t, append(noise(seconds, 7), "-c:a", "libmp3lame", "-q:a", "4", path)...)
		return
	}
	inputs := append(noise(signatureAt, 1), "-f", "lavfi", "-i", fmt.Sprintf("aevalsrc='%s':s=22050:d=3", jobSignatureExpr))
	inputs = append(inputs, noise(seconds-signatureAt-3, 2)...)
	ffmpegRun(t, append(inputs, "-filter_complex", "[0:a][1:a][2:a]concat=n=3:v=0:a=1[out]", "-map", "[out]", "-c:a", "libmp3lame", "-q:a", "4", path)...)
}

type signatureJobFixture struct {
	manager *Manager
	feed    *feed.Config
	storage *fs.Local
}

// newSignatureJobFixture stores two downloaded episodes of feed "show": "with" contains the clip at
// 20s of 60s, "without" does not; "pending" is not downloaded. The clip is uploaded as clip.wav.
func newSignatureJobFixture(t *testing.T, downloader Downloader) signatureJobFixture {
	t.Helper()
	requireMediaTools(t)
	database := newTestDB(t)
	storage := newTestLocalStorage(t)
	sigRoot := t.TempDir()
	feedConfig := &feed.Config{ID: "show", URL: "https://example.com/show", Format: model.FormatAudio, PageSize: 10}

	clip := filepath.Join(SignaturesDir(sigRoot, "show"), "clip.wav")
	require.NoError(t, os.MkdirAll(filepath.Dir(clip), 0o755))
	ffmpegRun(t, "-f", "lavfi", "-i", fmt.Sprintf("aevalsrc='%s':s=22050:d=3", jobSignatureExpr), clip)

	now := time.Now().UTC()
	episodes := []*model.Episode{
		{ID: "with", Title: "With clip", Status: model.EpisodePublished, PubDate: now, VideoURL: "https://example.com/with"},
		{ID: "without", Title: "Without clip", Status: model.EpisodePublished, PubDate: now.Add(-time.Hour), VideoURL: "https://example.com/without"},
		{ID: "pending", Title: "Not downloaded", Status: model.EpisodeNew, PubDate: now.Add(-2 * time.Hour), VideoURL: "https://example.com/pending"},
	}
	require.NoError(t, database.AddFeed(context.Background(), "show", &model.Feed{ID: "show", Title: "Show", Format: model.FormatAudio, Episodes: episodes}))
	writeEpisodeAudio(t, filepath.Join(storage.RootDir(), "show", "with.mp3"), 60, 20)
	writeEpisodeAudio(t, filepath.Join(storage.RootDir(), "show", "without.mp3"), 30, -1)

	manager := &Manager{
		hostname:   "https://podsync.test",
		downloader: downloader,
		db:         database,
		fs:         storage,
		feeds:      map[string]*feed.Config{"show": feedConfig},
		sigDir:     sigRoot,
	}
	return signatureJobFixture{manager: manager, feed: feedConfig, storage: storage}
}

func waitForJob(t *testing.T, m *Manager, id string) SignatureJob {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		job, ok := m.SignatureJob(id)
		require.True(t, ok)
		if job.finished() {
			return job
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish", id)
	return SignatureJob{}
}

var removeClip = SignatureRule{File: "clip.wav", Action: "remove_segment"}

func TestSignatureJobCheckFindsClip(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})

	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobCheck, FeedID: "show", EpisodeID: "with", Rule: removeClip})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)

	require.Equal(t, SignatureJobDone, job.State, job.Error)
	require.Len(t, job.Results, 1)
	result := job.Results[0]
	require.Empty(t, result.Error)
	require.Len(t, result.Matches, 1)
	assert.InDelta(t, 20, result.Matches[0].Start, 0.5)
	assert.InDelta(t, 23, result.Matches[0].End, 0.5)
	assert.InDelta(t, 3, result.RemoveSeconds, 0.5, "remove_segment would cut the clip itself")
	assert.InDelta(t, 60, result.Duration, 1)
}

func TestFinishedSignatureJobIsListedAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := mgmtstore.Open(ctx, path)
	require.NoError(t, err)
	f := newSignatureJobFixture(t, &fakeDownloader{})
	f.manager.SetFinishedJobStore(store)
	started, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobCheck, FeedID: "show", EpisodeID: "with", Rule: removeClip})
	require.NoError(t, err)
	finished := waitForJob(t, f.manager, started.ID)
	require.Equal(t, SignatureJobDone, finished.State)
	require.NoError(t, store.Close())

	reopened, _, err := mgmtstore.Open(ctx, path)
	require.NoError(t, err)
	defer reopened.Close()
	freshManager := &Manager{}
	freshManager.SetFinishedJobStore(reopened)
	restored, ok := freshManager.SignatureJob(started.ID)
	require.True(t, ok)
	assert.Equal(t, SignatureJobDone, restored.State)
	assert.Equal(t, finished.Results, restored.Results)
	listed := freshManager.SignatureJobs("show")
	require.Len(t, listed, 1)
	assert.Equal(t, started.ID, listed[0].ID)
	assert.Empty(t, freshManager.SignatureJobs("other"))
}

func TestSignatureJobScanCoversDownloadedEpisodes(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})

	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobScan, FeedID: "show", Rule: removeClip})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)

	require.Equal(t, SignatureJobDone, job.State, job.Error)
	assert.Equal(t, 2, job.Total, "only downloaded episodes are scanned")
	require.Len(t, job.Results, 2)
	assert.Equal(t, "with", job.Results[0].EpisodeID, "newest first")
	assert.Len(t, job.Results[0].Matches, 1)
	assert.Equal(t, "without", job.Results[1].EpisodeID)
	assert.Empty(t, job.Results[1].Matches)
	assert.Zero(t, job.Results[1].RemoveSeconds)

	jobs := f.manager.SignatureJobs("show")
	require.Len(t, jobs, 1)
	assert.Equal(t, job.ID, jobs[0].ID)
	assert.Empty(t, f.manager.SignatureJobs("other"))
}

func TestSignatureJobReportsEveryChange(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	var mu sync.Mutex
	var heard []string
	onChange := func(job SignatureJob) {
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, fmt.Sprintf("%s %d/%d", job.State, job.Completed, job.Total))
	}

	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobScan, FeedID: "show", Rule: removeClip, OnChange: onChange})
	require.NoError(t, err)
	waitForJob(t, f.manager, job.ID)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{"running 0/0", "running 0/2", "running 1/2", "running 2/2", "done 2/2"}, heard)
}

func TestStartSignatureJobValidates(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	tests := []struct {
		name    string
		req     SignatureJobRequest
		wantErr string
	}{
		{"unknown feed", SignatureJobRequest{Kind: SignatureJobScan, FeedID: "nope", Rule: removeClip}, "not found"},
		{"unknown kind", SignatureJobRequest{Kind: "delete", FeedID: "show", Rule: removeClip}, "unknown job kind"},
		{"bad action", SignatureJobRequest{Kind: SignatureJobScan, FeedID: "show", Rule: SignatureRule{File: "clip.wav", Action: "explode"}}, "invalid rule"},
		{"missing clip", SignatureJobRequest{Kind: SignatureJobScan, FeedID: "show", Rule: SignatureRule{File: "missing.wav", Action: "remove_segment"}}, "missing.wav"},
		{"unknown episode", SignatureJobRequest{Kind: SignatureJobCheck, FeedID: "show", EpisodeID: "nope", Rule: removeClip}, "not found"},
		{"episode not downloaded", SignatureJobRequest{Kind: SignatureJobApply, FeedID: "show", EpisodeID: "pending", Rule: removeClip}, "has not been downloaded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.manager.StartSignatureJob(tt.req)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
	assert.Empty(t, f.manager.SignatureJobs("show"), "rejected requests are never queued")
}

// fileDownloader serves a fresh copy of source for every download, optionally waiting on gate.
type fileDownloader struct {
	source string
	gate   chan struct{}
	calls  int
}

func (d *fileDownloader) Download(ctx context.Context, _ *feed.Config, _ *model.Episode) (io.ReadCloser, error) {
	d.calls++
	if d.gate != nil {
		select {
		case <-d.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	dir, err := os.MkdirTemp("", "podsync-test-download-")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(d.source)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "download.mp3")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return &removeOnClose{File: file, dir: dir}, nil
}

func (d *fileDownloader) PlaylistMetadata(context.Context, string) (ytdl.PlaylistMetadata, error) {
	return ytdl.PlaylistMetadata{}, nil
}

type removeOnClose struct {
	*os.File
	dir string
}

func (r *removeOnClose) Close() error {
	err := r.File.Close()
	_ = os.RemoveAll(r.dir)
	return err
}

// TestSignatureJobApplyReplacesMedia covers apply end to end: the episode is re-downloaded, the clip
// is cut from the fresh copy, and the published media, episode record and feed XML are updated.
func TestSignatureJobApplyReplacesMedia(t *testing.T) {
	original := filepath.Join(t.TempDir(), "original.mp3")
	writeEpisodeAudio(t, original, 60, 20)
	downloader := &fileDownloader{source: original}
	f := newSignatureJobFixture(t, downloader)

	preview, err := f.manager.PreviewReprocess(context.Background(), "show", "with")
	require.NoError(t, err)
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobApply, FeedID: "show", EpisodeID: "with", Rule: removeClip, PreviewToken: preview.Token})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)

	require.Equal(t, SignatureJobDone, job.State, job.Error)
	require.Len(t, job.Results, 1)
	result := job.Results[0]
	assert.True(t, result.Applied)
	assert.InDelta(t, 3, result.RemoveSeconds, 1)
	assert.Equal(t, 1, downloader.calls, "apply always starts from a fresh download")

	published := filepath.Join(f.storage.RootDir(), "show", "with.mp3")
	duration := resultDurationOrZero(context.Background(), published, logrus.New())
	assert.InDelta(t, 57, duration.Seconds(), 1, "the published media no longer contains the clip")

	episode, err := f.manager.db.GetEpisode(context.Background(), "show", "with")
	require.NoError(t, err)
	assert.Equal(t, result.SizeBytes, episode.Size)
	assert.Equal(t, "signature_applied", episode.ReasonCode)
	assert.Equal(t, model.EpisodePublished, episode.Status)
	require.NotNil(t, episode.Trim, "the outcome is recorded on the episode")
	assert.True(t, episode.Trim.Applied)
	assert.InDelta(t, 60, episode.Trim.OriginalSeconds, 1)
	assert.InDelta(t, 57, episode.Trim.FinalSeconds, 1)
	require.Len(t, episode.Trim.Segments, 1)
	assert.Equal(t, "clip.wav", episode.Trim.Segments[0].Category)
	assert.True(t, episode.Trim.Segments[0].Removed)
	assert.InDelta(t, 20, episode.Trim.Segments[0].Start, 0.5)

	xml, err := os.ReadFile(filepath.Join(f.storage.RootDir(), "show.xml"))
	require.NoError(t, err)
	assert.True(t, strings.Contains(string(xml), "with.mp3"))
}

// TestSignatureJobsRunOneAtATime checks jobs queue behind a running one and a queued job can be
// canceled before it starts.
func TestSignatureJobsRunOneAtATime(t *testing.T) {
	original := filepath.Join(t.TempDir(), "original.mp3")
	writeEpisodeAudio(t, original, 30, -1)
	downloader := &fileDownloader{source: original, gate: make(chan struct{})}
	f := newSignatureJobFixture(t, downloader)

	preview, err := f.manager.PreviewReprocess(context.Background(), "show", "without")
	require.NoError(t, err)
	first, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobApply, FeedID: "show", EpisodeID: "without", Rule: removeClip, PreviewToken: preview.Token})
	require.NoError(t, err)
	second, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobScan, FeedID: "show", Rule: removeClip})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		job, _ := f.manager.SignatureJob(first.ID)
		return job.State == SignatureJobRunning
	}, 10*time.Second, 10*time.Millisecond)
	queued, _ := f.manager.SignatureJob(second.ID)
	assert.Equal(t, SignatureJobQueued, queued.State, "the second job waits for the first")
	data, err := json.Marshal(queued)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"results":[]`, "a job without results yet serializes an empty list, not null")

	assert.True(t, f.manager.CancelSignatureJob(second.ID))
	canceled, _ := f.manager.SignatureJob(second.ID)
	assert.Equal(t, SignatureJobCanceled, canceled.State)

	close(downloader.gate)
	done := waitForJob(t, f.manager, first.ID)
	assert.Equal(t, SignatureJobDone, done.State, done.Error)
	assert.False(t, f.manager.CancelSignatureJob(first.ID), "a finished job cannot be canceled")
}

// TestSignatureJobApplyRelinksAudiobookshelf guards the ordering in applySignature: the old library
// hardlink can only be removed (as verifiably Podsync's) while the old media is still in place, and
// the new media must be linked afterwards, so the library ends up with the trimmed episode.
func TestSignatureJobApplyRelinksAudiobookshelf(t *testing.T) {
	skipWithoutInodes(t)
	original := filepath.Join(t.TempDir(), "original.mp3")
	writeEpisodeAudio(t, original, 60, 20)
	f := newSignatureJobFixture(t, &fileDownloader{source: original})
	f.feed.Audiobookshelf = audiobookshelf.FeedConfig{Enabled: true, Directory: "Show"}
	absRoot := filepath.Join(filepath.Dir(f.storage.RootDir()), "library")
	require.NoError(t, os.MkdirAll(absRoot, 0o755))
	f.manager.SetAudiobookshelfExporter(audiobookshelf.NewExporter(absRoot))

	episode, err := f.manager.db.GetEpisode(context.Background(), "show", "with")
	require.NoError(t, err)
	f.manager.exportToAudiobookshelf(context.Background(), f.feed, episode, "with.mp3")
	stored := filepath.Join(f.storage.RootDir(), "show", "with.mp3")
	linked := filepath.Join(absRoot, "Show", "with.mp3")
	requireHardlinked(t, stored, linked)

	preview, err := f.manager.PreviewReprocess(context.Background(), "show", "with")
	require.NoError(t, err)
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobApply, FeedID: "show", EpisodeID: "with", Rule: removeClip, PreviewToken: preview.Token})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)
	require.Equal(t, SignatureJobDone, job.State, job.Error)
	assert.Empty(t, job.Results[0].Warnings)

	requireHardlinked(t, stored, linked)
	assert.InDelta(t, 57, resultDurationOrZero(context.Background(), linked, logrus.New()).Seconds(), 1, "the library has the trimmed episode")
}
