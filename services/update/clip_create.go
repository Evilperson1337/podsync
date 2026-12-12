package update

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/audiosig"
	"github.com/mxpv/podsync/pkg/model"
)

const (
	// Waveform ranges decode at a higher rate than the whole-episode outline so a zoomed view keeps its detail.
	rangeWaveformRate   = 8000
	rangeWaveformMax    = 30 * time.Minute
	rangeWaveformPoints = 6000

	minClip = 500 * time.Millisecond
	maxClip = 120 * time.Second
)

// ErrClipExists means a clip with that name is already stored and replacing was not requested.
var ErrClipExists = errors.New("a clip with that name already exists")

var clipNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9 ._()-]*$`)

// EpisodeWaveformRange returns the loudness outline of one stretch of an episode's stored media in
// up to points peaks, so the admin interface can zoom in far enough to place a clip's edges to a few
// milliseconds. A range longer than 30 minutes is refused: use EpisodeWaveform for the whole episode.
func (u *Manager) EpisodeWaveformRange(ctx context.Context, feedID, episodeID string, start, duration time.Duration, points int) (Waveform, error) {
	if start < 0 || duration <= 0 {
		return Waveform{}, &AudioRequestError{Message: "start must not be negative and duration must be positive"}
	}
	if duration > rangeWaveformMax {
		return Waveform{}, &AudioRequestError{Message: "that range is too long to zoom into; the whole-episode outline covers it"}
	}
	if points < 10 || points > rangeWaveformPoints {
		points = rangeWaveformPoints
	}
	feedConfig, ok := u.currentFeeds()[feedID]
	if !ok {
		return Waveform{}, errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	episode, err := u.db.GetEpisode(ctx, feedID, episodeID)
	if err != nil {
		return Waveform{}, errors.Wrapf(err, "episode %q", episodeID)
	}
	path, ok := u.episodeMediaPath(feedConfig, episode)
	if !ok {
		return Waveform{}, errors.Wrap(model.ErrNotFound, "the episode's media is not available on local storage")
	}
	info, err := os.Stat(path)
	if err != nil {
		return Waveform{}, err
	}
	key := fmt.Sprintf("%s|%d|%d|%d|%d|%d", path, info.Size(), info.ModTime().UnixNano(), start.Milliseconds(), duration.Milliseconds(), points)

	c := &u.skipCache
	c.mu.Lock()
	for _, entry := range c.waveforms {
		if entry.key == key {
			c.mu.Unlock()
			return Waveform{Start: start.Seconds(), Duration: entry.duration, Peaks: entry.peaks}, nil
		}
	}
	c.mu.Unlock()

	waveform, err := computeRangeWaveform(ctx, path, start, duration, points)
	if err != nil {
		return Waveform{}, err
	}
	c.mu.Lock()
	c.waveforms = append(c.waveforms, waveformCacheEntry{key: key, duration: waveform.Duration, peaks: waveform.Peaks})
	if len(c.waveforms) > waveformCacheSize {
		c.waveforms = c.waveforms[1:]
	}
	c.mu.Unlock()
	waveform.Start = start.Seconds()
	return waveform, nil
}

func computeRangeWaveform(ctx context.Context, path string, start, duration time.Duration, points int) (Waveform, error) {
	rc, stderr, cmd, err := audiosig.FFmpegDecoder(ctx, path, rangeWaveformRate, start, duration)
	if err != nil {
		return Waveform{}, err
	}
	defer rc.Close()

	expected := int(duration.Seconds() * rangeWaveformRate)
	perBucket := int(math.Ceil(float64(expected) / float64(points)))
	if perBucket < 1 {
		perBucket = 1
	}
	var peaks []float64
	var peak float64
	count, total := 0, 0
	buf := make([]byte, 32*1024)
	var carry []byte
	for {
		n, readErr := rc.Read(buf)
		data := append(carry, buf[:n]...)
		usable := len(data) &^ 1
		for i := 0; i < usable; i += 2 {
			sample := math.Abs(float64(int16(uint16(data[i])|uint16(data[i+1])<<8))) / 32768
			if sample > peak {
				peak = sample
			}
			count++
			total++
			if count == perBucket {
				peaks = append(peaks, math.Round(peak*100)/100)
				peak, count = 0, 0
			}
		}
		carry = append([]byte(nil), data[usable:]...)
		if readErr != nil {
			if readErr != io.EOF {
				return Waveform{}, readErr
			}
			break
		}
	}
	if count > 0 {
		peaks = append(peaks, math.Round(peak*100)/100)
	}
	if err := cmd.Wait(); err != nil && ctx.Err() == nil {
		return Waveform{}, fmt.Errorf("could not decode the episode: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	if len(peaks) == 0 {
		return Waveform{}, &AudioRequestError{Message: "there is no audio in that range"}
	}
	return Waveform{Duration: float64(total) / rangeWaveformRate, Peaks: peaks}, nil
}

// ClipRequest asks for a stretch of an episode to be saved as a signature clip.
type ClipRequest struct {
	EpisodeID string `json:"episode_id"`
	// Start and End are seconds into the episode's stored media.
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	// Name is the clip's file name; ".wav" is added when it has no extension.
	Name    string `json:"name"`
	Replace bool   `json:"replace"`
}

// CreatedClip describes a clip written by CreateClip.
type CreatedClip struct {
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
	Start      float64   `json:"start"`
	End        float64   `json:"end"`
}

// CreateClip saves a stretch of an episode's stored media as a signature clip in the feed's
// signatures directory, where the signature tools use it like an uploaded file. It is written as
// mono 22.05 kHz WAV, the form detection already decodes to.
func (u *Manager) CreateClip(ctx context.Context, feedID string, req ClipRequest) (CreatedClip, error) {
	feedConfig, ok := u.currentFeeds()[feedID]
	if !ok {
		return CreatedClip{}, errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	if u.sigDir == "" {
		return CreatedClip{}, &AudioRequestError{Message: "no signatures root is configured, so there is nowhere to store a clip"}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return CreatedClip{}, &AudioRequestError{Message: "a clip name is required"}
	}
	if filepath.Ext(name) == "" {
		name += ".wav"
	}
	if !strings.EqualFold(filepath.Ext(name), ".wav") {
		return CreatedClip{}, &AudioRequestError{Message: "clips created from an episode are saved as .wav files"}
	}
	if name != filepath.Base(name) || !clipNamePattern.MatchString(name) || strings.EqualFold(name, "rules.json") {
		return CreatedClip{}, &AudioRequestError{Message: fmt.Sprintf("clip name %q may only contain letters, digits, spaces and . _ - ( )", name)}
	}
	if math.IsNaN(req.Start) || math.IsNaN(req.End) || req.Start < 0 || req.End <= req.Start {
		return CreatedClip{}, &AudioRequestError{Message: "the end must be after the start, and the start must not be negative"}
	}
	start, end := secondsToDuration(req.Start), secondsToDuration(req.End)
	length := end - start
	if length < minClip {
		return CreatedClip{}, &AudioRequestError{Message: fmt.Sprintf("a clip must be at least %.1f seconds long", minClip.Seconds())}
	}
	if length > maxClip {
		return CreatedClip{}, &AudioRequestError{Message: fmt.Sprintf("a clip must be at most %.0f seconds long", maxClip.Seconds())}
	}
	episode, err := u.db.GetEpisode(ctx, feedID, req.EpisodeID)
	if err != nil {
		return CreatedClip{}, errors.Wrapf(err, "episode %q", req.EpisodeID)
	}
	if !model.IsEpisodePublishable(episode.Status) {
		return CreatedClip{}, &AudioRequestError{Message: "download this episode before capturing a clip"}
	}
	path, ok := u.episodeMediaPath(feedConfig, episode)
	if !ok {
		return CreatedClip{}, errors.Wrap(model.ErrNotFound, "the episode's media is not available on local storage")
	}
	if media := resultDurationOrZero(ctx, path, log.WithField("feed_id", feedID)); media > 0 && start >= media {
		return CreatedClip{}, &AudioRequestError{Message: fmt.Sprintf("the start is past the end of the episode (%.1fs long)", media.Seconds())}
	}

	dir := SignaturesDir(u.sigDir, feedID)
	target := filepath.Join(dir, name)
	if _, err := os.Stat(target); err == nil && !req.Replace {
		return CreatedClip{}, errors.Wrapf(ErrClipExists, "%q", name)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return CreatedClip{}, errors.Wrap(err, "could not create the signatures directory")
	}
	tmp, err := os.CreateTemp(dir, ".clip-*.wav")
	if err != nil {
		return CreatedClip{}, err
	}
	tmpName := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpName)
	if err := audiosig.ExtractClip(ctx, path, tmpName, start, length); err != nil {
		return CreatedClip{}, err
	}
	info, err := os.Stat(tmpName)
	if err != nil || info.Size() <= 44 {
		return CreatedClip{}, &AudioRequestError{Message: "there is no audio in that range"}
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return CreatedClip{}, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return CreatedClip{}, errors.Wrap(err, "could not store the clip")
	}
	stored, err := os.Stat(target)
	if err != nil {
		return CreatedClip{}, err
	}
	return CreatedClip{Name: name, Size: stored.Size(), ModifiedAt: stored.ModTime(), Start: req.Start, End: req.End}, nil
}
