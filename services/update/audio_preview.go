package update

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/model"
)

const (
	// maxSnippet bounds how much of an episode one preview request may render.
	maxSnippet = 90 * time.Second
	// maxSnippetRenders bounds how many previews are rendered at once; each runs ffmpeg.
	maxSnippetRenders = 2
)

var snippetSlots = make(chan struct{}, maxSnippetRenders)

// AudioRequestError reports an audio preview request that cannot be served as asked.
type AudioRequestError struct{ Message string }

func (e *AudioRequestError) Error() string { return e.Message }

// EpisodeSnippet renders duration of an episode's stored media, starting at start, as mono 22.05 kHz
// WAV so the admin interface can play a detected section for manual confirmation. The episode must
// belong to the feed and have its media on local storage.
func (u *Manager) EpisodeSnippet(ctx context.Context, feedID, episodeID string, start, duration time.Duration) ([]byte, error) {
	if start < 0 || duration <= 0 {
		return nil, &AudioRequestError{Message: "start must not be negative and duration must be positive"}
	}
	if duration > maxSnippet {
		duration = maxSnippet
	}
	feedConfig, ok := u.currentFeeds()[feedID]
	if !ok {
		return nil, errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	episode, err := u.db.GetEpisode(ctx, feedID, episodeID)
	if err != nil {
		return nil, errors.Wrapf(err, "episode %q", episodeID)
	}
	path, ok := u.episodeMediaPath(feedConfig, episode)
	if !ok {
		return nil, errors.Wrap(model.ErrNotFound, "the episode's media is not available on local storage")
	}

	select {
	case snippetSlots <- struct{}{}:
		defer func() { <-snippetSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// ffmpeg writes to a file rather than a pipe so the WAV header carries the real length, which
	// lets the browser show the duration and seek.
	out, err := os.CreateTemp("", "podsync-snippet-*.wav")
	if err != nil {
		return nil, err
	}
	out.Close()
	defer os.Remove(out.Name())
	cmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-nostdin", "-v", "error",
		"-ss", fmt.Sprintf("%.3f", start.Seconds()), "-i", path, "-t", fmt.Sprintf("%.3f", duration.Seconds()),
		"-vn", "-ac", "1", "-ar", "22050", "-f", "wav", out.Name())
	if output, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("could not render the preview: %w (%s)", err, strings.TrimSpace(string(output)))
	}
	return os.ReadFile(out.Name())
}

// SignatureClipPath resolves a signature clip of a feed to its file for playback. Only a plain file
// name inside the feed's signatures directory is accepted.
func (u *Manager) SignatureClipPath(feedID, name string) (string, error) {
	if _, ok := u.currentFeeds()[feedID]; !ok {
		return "", errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	if u.sigDir == "" {
		return "", errors.Wrap(model.ErrNotFound, "no signatures root is configured")
	}
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return "", &AudioRequestError{Message: "invalid clip name"}
	}
	path := filepath.Join(SignaturesDir(u.sigDir, feedID), name)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.Wrapf(model.ErrNotFound, "clip %q", name)
	}
	return path, nil
}

// EpisodeMediaPath returns the stored media file of an episode, for playing the whole episode with
// seeking. The episode must belong to the feed and have its media on local storage.
func (u *Manager) EpisodeMediaPath(ctx context.Context, feedID, episodeID string) (string, error) {
	feedConfig, ok := u.currentFeeds()[feedID]
	if !ok {
		return "", errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	episode, err := u.db.GetEpisode(ctx, feedID, episodeID)
	if err != nil {
		return "", errors.Wrapf(err, "episode %q", episodeID)
	}
	path, ok := u.episodeMediaPath(feedConfig, episode)
	if !ok {
		return "", errors.Wrap(model.ErrNotFound, "the episode's media is not available on local storage")
	}
	return path, nil
}
