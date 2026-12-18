package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// learnJingleExpr is an 8 second jingle with a sweeping tone and a gated overtone.
const learnJingleExpr = "0.6*sin(2*PI*(300+40*t)*t)*abs(sin(2*PI*0.9*t))+0.3*sin(2*PI*900*t)*gt(sin(2*PI*0.37*t),0)"

// writeShowEpisode renders an episode of pink noise (seed varies per episode). With intro, the
// jingle opens it; with outro it closes it.
func writeShowEpisode(t *testing.T, path string, seed int, intro, outro bool) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	var inputs []string
	n := 0
	add := func(spec ...string) { inputs = append(inputs, spec...); n++ }
	jingle := []string{"-f", "lavfi", "-i", fmt.Sprintf("aevalsrc='%s':s=22050:d=8", learnJingleExpr)}
	if intro {
		add(jingle...)
	}
	add("-f", "lavfi", "-i", fmt.Sprintf("anoisesrc=c=pink:a=0.1:r=22050:d=60:seed=%d", seed))
	if outro {
		add(jingle...)
	}
	filter := ""
	for i := 0; i < n; i++ {
		filter += fmt.Sprintf("[%d:a]", i)
	}
	filter += fmt.Sprintf("concat=n=%d:v=0:a=1[o]", n)
	ffmpegRun(t, append(inputs, "-filter_complex", filter, "-map", "[o]", "-c:a", "libmp3lame", "-q:a", "4", path)...)
}

func newLearnFixture(t *testing.T, withIntro, withOutro []bool) (*Manager, string) {
	t.Helper()
	f := newSignatureJobFixture(t, &fakeDownloader{})
	feedConfig := &feed.Config{ID: "learn", URL: "https://example.com/learn", Format: model.FormatAudio, PageSize: 10}
	f.manager.feeds["learn"] = feedConfig
	now := time.Now().UTC()
	episodes := make([]*model.Episode, 0, len(withIntro))
	for i := range withIntro {
		id := fmt.Sprintf("ep%d", i)
		episodes = append(episodes, &model.Episode{ID: id, Title: "Episode " + id, Status: model.EpisodePublished, PubDate: now.Add(-time.Duration(i) * time.Hour)})
		writeShowEpisode(t, filepath.Join(f.storage.RootDir(), "learn", id+".mp3"), 10+i, withIntro[i], withOutro[i])
	}
	require.NoError(t, f.manager.db.AddFeed(context.Background(), "learn", &model.Feed{ID: "learn", Format: model.FormatAudio, Episodes: episodes}))
	return f.manager, SignaturesDir(f.manager.sigDir, "learn")
}

func TestLearnClipFindsRepeatedIntro(t *testing.T) {
	m, dir := newLearnFixture(t, []bool{true, true, true, false}, []bool{false, false, false, false})

	clip, err := m.LearnClip(context.Background(), "learn", LearnClipRequest{Kind: LearnIntro})
	require.NoError(t, err)
	assert.Equal(t, LearnIntro, clip.Kind)
	assert.InDelta(t, 0, clip.Start, 1.5, "the intro opens the episode")
	assert.InDelta(t, 8, clip.End-clip.Start, 1.2, "about the jingle's length, not padded by chunk overlap")
	assert.Equal(t, 4, clip.Compared)
	assert.GreaterOrEqual(t, clip.Support, 2)
	assert.Equal(t, "cut_before", clip.Rule.Action)
	assert.Equal(t, clip.File, clip.Rule.File)
	assert.FileExists(t, filepath.Join(dir, clip.File))

	found := 0
	for _, episode := range clip.Episodes {
		if episode.Found {
			found++
		}
		if episode.EpisodeID == "ep3" {
			assert.False(t, episode.Found, "the episode without the jingle does not match")
		}
	}
	assert.GreaterOrEqual(t, found, 3)

	// The learned clip is a valid signature: it is found again in an episode that has the intro.
	job, err := m.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobCheck, FeedID: "learn", EpisodeID: "ep1", Rule: clip.Rule})
	require.NoError(t, err)
	job = waitForJob(t, m, job.ID)
	require.Equal(t, SignatureJobDone, job.State, job.Error)
	require.Len(t, job.Results, 1)
	assert.Len(t, job.Results[0].Matches, 1, "the extracted clip matches the intro")
}

func TestLearnClipFindsRepeatedOutro(t *testing.T) {
	m, _ := newLearnFixture(t, []bool{false, false, false, false}, []bool{true, true, true, true})
	clip, err := m.LearnClip(context.Background(), "learn", LearnClipRequest{Kind: LearnOutro})
	require.NoError(t, err)
	assert.Equal(t, "cut_after", clip.Rule.Action)
	assert.InDelta(t, 60, clip.Start, 4, "the outro starts about 60s into a 68s episode")
}

func TestLearnClipErrors(t *testing.T) {
	m, _ := newLearnFixture(t, []bool{false, false, false}, []bool{false, false, false})
	_, err := m.LearnClip(context.Background(), "learn", LearnClipRequest{Kind: LearnIntro})
	assert.ErrorIs(t, err, ErrNoRepeatFound, "episodes with unrelated openings share nothing")

	_, err = m.LearnClip(context.Background(), "learn", LearnClipRequest{Kind: "middle"})
	assert.Error(t, err)
	_, err = m.LearnClip(context.Background(), "nope", LearnClipRequest{Kind: LearnIntro})
	assert.ErrorIs(t, err, model.ErrNotFound)

	few, _ := newLearnFixture(t, []bool{true, true}, []bool{false, false})
	_, err = few.LearnClip(context.Background(), "learn", LearnClipRequest{Kind: LearnIntro})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at least 3")
}
