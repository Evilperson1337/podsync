package update

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
)

func TestEpisodeSnippetRendersPlayableWAV(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})

	data, err := f.manager.EpisodeSnippet(context.Background(), "show", "with", 18*time.Second, 8*time.Second)
	require.NoError(t, err)
	require.Greater(t, len(data), 44)
	assert.Equal(t, "RIFF", string(data[0:4]))
	assert.Equal(t, "WAVE", string(data[8:12]))
	// The header carries the real length (not a streaming placeholder), so browsers can seek.
	assert.Equal(t, uint32(len(data)-8), binary.LittleEndian.Uint32(data[4:8]))
	sampleRate := binary.LittleEndian.Uint32(data[24:28])
	assert.EqualValues(t, 22050, sampleRate)
	seconds := float64(len(data)-44) / float64(sampleRate*2)
	assert.InDelta(t, 8, seconds, 0.3)

	capped, err := f.manager.EpisodeSnippet(context.Background(), "show", "with", 0, time.Hour)
	require.NoError(t, err)
	assert.Less(t, len(capped), 60*22050*2+4096, "a request for an hour is capped to the 60s the episode has")
}

func TestEpisodeSnippetRejectsBadRequests(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	ctx := context.Background()

	_, err := f.manager.EpisodeSnippet(ctx, "show", "with", -time.Second, time.Second)
	var request *AudioRequestError
	assert.ErrorAs(t, err, &request)
	_, err = f.manager.EpisodeSnippet(ctx, "show", "with", 0, 0)
	assert.ErrorAs(t, err, &request)
	_, err = f.manager.EpisodeSnippet(ctx, "nope", "with", 0, time.Second)
	assert.ErrorIs(t, err, model.ErrNotFound)
	_, err = f.manager.EpisodeSnippet(ctx, "show", "pending", 0, time.Second)
	assert.Error(t, err, "an episode that was never downloaded has no media")
}

func TestSignatureClipPathOnlyServesClips(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})

	path, err := f.manager.SignatureClipPath("show", "clip.wav")
	require.NoError(t, err)
	assert.FileExists(t, path)

	for _, name := range []string{"", "../clip.wav", "sub/clip.wav", "/etc/passwd", ".hidden", ".."} {
		_, err := f.manager.SignatureClipPath("show", name)
		var request *AudioRequestError
		assert.ErrorAs(t, err, &request, "name %q must be refused", name)
	}
	_, err = f.manager.SignatureClipPath("show", "missing.wav")
	assert.ErrorIs(t, err, model.ErrNotFound)
	_, err = f.manager.SignatureClipPath("nope", "clip.wav")
	assert.ErrorIs(t, err, model.ErrNotFound)

	// A directory with a clip-like name is not a clip.
	require.NoError(t, os.MkdirAll(filepath.Join(SignaturesDir(f.manager.sigDir, "show"), "folder.wav"), 0o755))
	_, err = f.manager.SignatureClipPath("show", "folder.wav")
	assert.ErrorIs(t, err, model.ErrNotFound)
}

func TestEpisodeWaveformRangeZoomsIn(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	// The "with" episode is 60s of quiet noise with a loud 3s clip at 20s.
	zoomed, err := f.manager.EpisodeWaveformRange(context.Background(), "show", "with", 18*time.Second, 8*time.Second, 400)
	require.NoError(t, err)
	assert.Equal(t, 18.0, zoomed.Start)
	assert.InDelta(t, 8, zoomed.Duration, 0.3)
	assert.InDelta(t, 400, len(zoomed.Peaks), 5, "a short range keeps the requested resolution")

	// The clip starts 2s into the window: the second half of the window is louder than the first 1.5s.
	quiet, loud := 0.0, 0.0
	for i, peak := range zoomed.Peaks {
		at := float64(i) / float64(len(zoomed.Peaks)) * zoomed.Duration
		switch {
		case at < 1.5 && peak > quiet:
			quiet = peak
		case at > 2.5 && at < 4.5 && peak > loud:
			loud = peak
		}
	}
	assert.Greater(t, loud, quiet*1.5, "the clip stands out from the noise around it")

	_, err = f.manager.EpisodeWaveformRange(context.Background(), "show", "with", 0, 2*time.Hour, 400)
	var request *AudioRequestError
	assert.ErrorAs(t, err, &request)
	_, err = f.manager.EpisodeWaveformRange(context.Background(), "show", "pending", 0, time.Second, 400)
	assert.Error(t, err)
}

func TestCreateClipFromEpisode(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	ctx := context.Background()
	clip, err := f.manager.CreateClip(ctx, "show", ClipRequest{EpisodeID: "with", Start: 20, End: 23, Name: "manual intro"})
	require.NoError(t, err)
	assert.Equal(t, "manual intro.wav", clip.Name, "the extension is added")
	path := filepath.Join(SignaturesDir(f.manager.sigDir, "show"), clip.Name)
	assert.FileExists(t, path)

	// The hand-cut clip works as a signature: it is found where it was cut from.
	// The fixture's periodic test tone has a modest peak ratio, so the ratio threshold is relaxed;
	// the match itself is near-perfect.
	rule := SignatureRule{File: clip.Name, Action: "remove_segment", MinPeakRatio: 1.05}
	job, err := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobCheck, FeedID: "show", EpisodeID: "with", Rule: rule})
	require.NoError(t, err)
	job = waitForJob(t, f.manager, job.ID)
	require.Equal(t, SignatureJobDone, job.State, job.Error)
	require.Len(t, job.Results[0].Matches, 1)
	assert.InDelta(t, 20, job.Results[0].Matches[0].Start, 0.6)
	assert.Greater(t, job.Results[0].Matches[0].Confidence, 0.9)

	_, err = f.manager.CreateClip(ctx, "show", ClipRequest{EpisodeID: "with", Start: 20, End: 23, Name: "manual intro"})
	assert.ErrorIs(t, err, ErrClipExists)
	_, err = f.manager.CreateClip(ctx, "show", ClipRequest{EpisodeID: "with", Start: 20, End: 24, Name: "manual intro.wav", Replace: true})
	assert.NoError(t, err, "replace overwrites")
}

func TestCreateClipValidation(t *testing.T) {
	downloader := &fakeDownloader{}
	f := newSignatureJobFixture(t, downloader)
	ctx := context.Background()
	bad := func(req ClipRequest, contains string) {
		t.Helper()
		_, err := f.manager.CreateClip(ctx, "show", req)
		var request *AudioRequestError
		require.ErrorAs(t, err, &request, "%+v", req)
		assert.Contains(t, err.Error(), contains)
	}
	bad(ClipRequest{EpisodeID: "with", Start: 5, End: 5, Name: "a"}, "after the start")
	bad(ClipRequest{EpisodeID: "with", Start: -1, End: 5, Name: "a"}, "after the start")
	bad(ClipRequest{EpisodeID: "with", Start: 5, End: 5.2, Name: "a"}, "at least")
	bad(ClipRequest{EpisodeID: "with", Start: 0, End: 200, Name: "a"}, "at most")
	bad(ClipRequest{EpisodeID: "with", Start: 5, End: 8, Name: ""}, "name is required")
	bad(ClipRequest{EpisodeID: "with", Start: 5, End: 8, Name: "../escape"}, "may only contain")
	bad(ClipRequest{EpisodeID: "with", Start: 5, End: 8, Name: "sub/dir.wav"}, "may only contain")
	bad(ClipRequest{EpisodeID: "with", Start: 5, End: 8, Name: "rules.json"}, ".wav")
	bad(ClipRequest{EpisodeID: "with", Start: 5, End: 8, Name: "clip.mp3"}, ".wav")
	bad(ClipRequest{EpisodeID: "with", Start: 500, End: 503, Name: "late"}, "past the end")

	_, err := f.manager.CreateClip(ctx, "show", ClipRequest{EpisodeID: "pending", Start: 1, End: 3, Name: "x"})
	var request *AudioRequestError
	require.ErrorAs(t, err, &request)
	assert.Contains(t, request.Message, "download this episode")
	assert.Empty(t, downloader.called, "capture must not start a download")
	_, err = f.manager.CreateClip(ctx, "nope", ClipRequest{EpisodeID: "with", Start: 1, End: 3, Name: "x"})
	assert.ErrorIs(t, err, model.ErrNotFound)
}

func TestEpisodeMediaPath(t *testing.T) {
	f := newSignatureJobFixture(t, &fakeDownloader{})
	path, err := f.manager.EpisodeMediaPath(context.Background(), "show", "with")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(f.storage.RootDir(), "show", "with.mp3"), path)
	_, err = f.manager.EpisodeMediaPath(context.Background(), "show", "pending")
	assert.Error(t, err)
	_, err = f.manager.EpisodeMediaPath(context.Background(), "nope", "with")
	assert.ErrorIs(t, err, model.ErrNotFound)
}
