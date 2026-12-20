package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/audiosig"
	"github.com/mxpv/podsync/pkg/model"
)

// Kinds of repeated clip LearnClip looks for.
const (
	LearnIntro = "intro"
	LearnOutro = "outro"
)

const (
	learnDefaultEpisodes = 6
	learnMaxEpisodes     = 12
	learnMinEpisodes     = 3
	learnWindow          = 120 * time.Second
)

// LearnClipRequest asks for a repeated intro or outro to be found across a feed's episodes.
type LearnClipRequest struct {
	Kind string `json:"kind"`
	// Episodes is how many of the newest downloaded episodes to compare (default 6, at most 12).
	Episodes int `json:"episodes,omitempty"`
}

// LearnedClipEpisode reports whether the candidate clip was found in one compared episode.
type LearnedClipEpisode struct {
	EpisodeID string `json:"episode_id"`
	Title     string `json:"title"`
	Found     bool   `json:"found"`
	// Start is where the clip begins in the stored media, in seconds.
	Start float64 `json:"start"`
	Score float64 `json:"score"`
}

// LearnedClip is a candidate signature clip taken from audio that repeats across episodes. The clip
// file is already written to the feed's signatures directory; Rule is the suggested rule for it.
type LearnedClip struct {
	Kind string `json:"kind"`
	File string `json:"file"`
	// Start and End locate the clip in the reference episode's stored media, in seconds.
	Start            float64              `json:"start"`
	End              float64              `json:"end"`
	ReferenceEpisode string               `json:"reference_episode"`
	Score            float64              `json:"score"`
	Support          int                  `json:"support"`
	Compared         int                  `json:"compared"`
	Episodes         []LearnedClipEpisode `json:"episodes"`
	Rule             SignatureRule        `json:"rule"`
}

// LearnInputError reports a request that cannot be carried out as given, such as too few episodes.
type LearnInputError struct{ Message string }

func (e *LearnInputError) Error() string { return e.Message }

// ErrNoRepeatFound means the compared episodes share no repeated audio of the requested kind.
var ErrNoRepeatFound = errors.New("no audio repeats across these episodes")

type learnSample struct {
	episode *model.Episode
	path    string
	start   time.Duration // start of the analyzed window in the media
}

// LearnClip compares the start (intro) or end (outro) of a feed's most recent stored episodes, finds
// audio they share, and writes it to the feed's signatures directory as a candidate clip. It only
// reads stored media and writes one new clip file; the caller decides whether to add a rule for it.
func (u *Manager) LearnClip(ctx context.Context, feedID string, req LearnClipRequest) (LearnedClip, error) {
	feedConfig, ok := u.currentFeeds()[feedID]
	if !ok {
		return LearnedClip{}, errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	if req.Kind != LearnIntro && req.Kind != LearnOutro {
		return LearnedClip{}, &LearnInputError{Message: fmt.Sprintf("kind must be %q or %q", LearnIntro, LearnOutro)}
	}
	if u.sigDir == "" {
		return LearnedClip{}, &LearnInputError{Message: "no signatures root is configured, so there is nowhere to store a clip"}
	}
	count := req.Episodes
	switch {
	case count <= 0:
		count = learnDefaultEpisodes
	case count > learnMaxEpisodes:
		count = learnMaxEpisodes
	}
	logger := log.WithFields(log.Fields{"feed_id": feedID, "kind": req.Kind})

	var episodes []*model.Episode
	if err := u.db.WalkEpisodes(ctx, feedID, func(episode *model.Episode) error {
		if model.IsEpisodePublishable(episode.Status) {
			if _, ok := u.episodeMediaPath(feedConfig, episode); ok {
				episodes = append(episodes, episode)
			}
		}
		return nil
	}); err != nil {
		return LearnedClip{}, err
	}
	sort.Slice(episodes, func(i, j int) bool { return episodes[i].PubDate.After(episodes[j].PubDate) })
	if len(episodes) > count {
		episodes = episodes[:count]
	}
	if len(episodes) < learnMinEpisodes {
		return LearnedClip{}, &LearnInputError{Message: fmt.Sprintf("need at least %d downloaded episodes with stored media to compare; this feed has %d (finding a clip needs local storage)", learnMinEpisodes, len(episodes))}
	}

	cfg := audiosig.EnvelopeConfig{SampleRate: 4000, EnvFPS: 25}
	samples := make([]learnSample, 0, len(episodes))
	envelopes := make([][]float64, 0, len(episodes))
	for _, episode := range episodes {
		path, _ := u.episodeMediaPath(feedConfig, episode)
		var start time.Duration
		if req.Kind == LearnOutro {
			if duration := resultDurationOrZero(ctx, path, logger); duration > learnWindow {
				start = duration - learnWindow
			}
		}
		stats, err := audiosig.WindowEnvelope(ctx, path, start, learnWindow, cfg)
		if err != nil {
			return LearnedClip{}, err
		}
		samples = append(samples, learnSample{episode: episode, path: path, start: start})
		envelopes = append(envelopes, stats.Values)
	}

	repeat, found := audiosig.FindRepeats(envelopes, audiosig.RepeatOptions{FPS: cfg.EnvFPS})
	if !found {
		return LearnedClip{}, ErrNoRepeatFound
	}
	reference := samples[repeat.Reference]
	clipStart := reference.start + repeat.Start
	clipLength := repeat.End - repeat.Start

	dir := SignaturesDir(u.sigDir, feedID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return LearnedClip{}, errors.Wrap(err, "could not create the signatures directory")
	}
	name := fmt.Sprintf("learned-%s-%s.wav", req.Kind, time.Now().UTC().Format("20060102-150405"))
	if err := audiosig.ExtractClip(ctx, reference.path, filepath.Join(dir, name), clipStart, clipLength); err != nil {
		return LearnedClip{}, err
	}

	result := LearnedClip{
		Kind: req.Kind, File: name, Start: clipStart.Seconds(), End: (clipStart + clipLength).Seconds(),
		ReferenceEpisode: reference.episode.ID, Score: repeat.Score, Support: repeat.Support(), Compared: len(samples),
		Rule: SignatureRule{File: name, Action: "cut_before"},
	}
	if req.Kind == LearnOutro {
		result.Rule.Action = "cut_after"
	}
	matched := map[int]audiosig.RepeatMatch{repeat.Reference: {Input: repeat.Reference, Start: repeat.Start, Score: 1}}
	for _, match := range repeat.Matches {
		matched[match.Input] = match
	}
	for i, sample := range samples {
		entry := LearnedClipEpisode{EpisodeID: sample.episode.ID, Title: sample.episode.Title}
		if match, ok := matched[i]; ok {
			entry.Found, entry.Start, entry.Score = true, (sample.start + match.Start).Seconds(), match.Score
		}
		result.Episodes = append(result.Episodes, entry)
	}
	logger.WithFields(log.Fields{"file": name, "start": result.Start, "end": result.End, "support": result.Support, "compared": result.Compared}).Info("Learned a repeated clip")
	return result, nil
}
