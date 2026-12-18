package ytdl

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/redact"
)

// binaryCandidates are the downloader names searched on PATH when downloader.custom_binary is
// unset. yt-dlp, the maintained fork, comes first; youtube-dl is kept for existing installs, such as
// the Docker image, which installs yt-dlp under that name.
var binaryCandidates = []string{"yt-dlp", "youtube-dl"}

// findBinary returns the path of the first binaryCandidates entry lookPath finds.
func findBinary(lookPath func(string) (string, error)) (string, error) {
	for _, name := range binaryCandidates {
		if path, err := lookPath(name); err == nil {
			return path, nil
		}
	}
	return "", errors.Errorf("no youtube-dl compatible binary found on PATH (looked for %s); install yt-dlp or set downloader.custom_binary", strings.Join(binaryCandidates, ", "))
}

// RumbleUserAgent identifies Podsync to Rumble, for both scraping and yt-dlp. Rumble's Cloudflare
// rules challenge (HTTP 403) requests that claim a browser User-Agent without being a browser,
// which yt-dlp's default does, while an honestly identified client is served normally.
const RumbleUserAgent = "PodsyncRumble/1.0 (+https://github.com/mxpv/podsync)"

// DefaultDownloadTimeout is the per-episode download timeout used when Config.Timeout is unset.
const DefaultDownloadTimeout = 10 * time.Minute

// PlaylistMetadataThumbnail is one thumbnail image reported by youtube-dl for a playlist.
type PlaylistMetadataThumbnail struct {
	Id         string `json:"id"`
	Url        string `json:"url"`
	Resolution string `json:"resolution"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
}

// PlaylistMetadata is youtube-dl's JSON description of a YouTube playlist, as returned by
// YoutubeDl.PlaylistMetadata. Only the fields Podsync uses are decoded; youtube-dl's output has
// many more.
type PlaylistMetadata struct {
	Id          string                      `json:"id"`
	Title       string                      `json:"title"`
	Description string                      `json:"description"`
	Thumbnails  []PlaylistMetadataThumbnail `json:"thumbnails"`
	Channel     string                      `json:"channel"`
	ChannelId   string                      `json:"channel_id"`
	ChannelUrl  string                      `json:"channel_url"`
	WebpageUrl  string                      `json:"webpage_url"`
}

// ErrTooManyRequests is returned when youtube-dl's output indicates the provider responded with
// HTTP 429, so callers can back off without treating it as a fatal download failure.
var (
	ErrTooManyRequests = errors.New(http.StatusText(http.StatusTooManyRequests))
)

// Config is a youtube-dl related configuration
type Config struct {
	// SelfUpdate lets the Engine Room (pkg/engine) fetch new yt-dlp releases. Off by default.
	SelfUpdate bool `toml:"self_update" doc:"Fetch new yt-dlp releases every 24 hours and keep the last three, so one can be rolled back. Off by default. Ignored when custom_binary is set."`
	// Timeout in minutes for youtube-dl process to finish download
	Timeout int `toml:"timeout" doc:"Download timeout per episode, in minutes (default 10)."`
	// CustomBinary is a custom path to youtube-dl, this allows using various youtube-dl forks.
	CustomBinary string `toml:"custom_binary" doc:"Path or name of a youtube-dl compatible binary to use. Defaults to yt-dlp, then youtube-dl, found on PATH. Disables self_update."`
}

// YoutubeDl runs a youtube-dl-compatible binary to download episode media and, for YouTube
// playlists, to fetch metadata the Data API doesn't provide directly. Create one with New.
type YoutubeDl struct {
	// path is the binary to run. The Engine Room (pkg/engine) swaps it on rollback or
	// self-update. A kept binary is never rewritten in place, so a call that already started
	// finishes with the binary it read, and calls never wait for each other.
	path    atomic.Pointer[string]
	timeout time.Duration

	versionMu sync.Mutex
	versions  map[string]string
	depsMu    sync.Mutex
	deps      []string
}

// newYoutubeDl returns a YoutubeDl that runs path.
func newYoutubeDl(path string, timeout time.Duration) *YoutubeDl {
	dl := &YoutubeDl{timeout: timeout, versions: map[string]string{}}
	dl.UseBinary(path)
	return dl
}

// Binary is the path of the binary that runs.
func (dl *YoutubeDl) Binary() string {
	return *dl.path.Load()
}

// UseBinary makes later calls run path.
func (dl *YoutubeDl) UseBinary(path string) {
	dl.path.Store(&path)
}

// New locates a youtube-dl-compatible binary (cfg.CustomBinary if set, otherwise the first of
// binaryCandidates on PATH), verifies it runs and that ffmpeg or avconv is available, and returns a ready-to-use
// YoutubeDl. Self-update is not done here: the Engine Room (pkg/engine) keeps downloaded versions
// and hands the one to run to UseBinary.
func New(ctx context.Context, cfg Config) (*YoutubeDl, error) {
	var (
		path string
		err  error
	)

	if cfg.CustomBinary != "" {
		path = cfg.CustomBinary

		// Don't update custom youtube-dl binaries.
		log.Warnf("using custom youtube-dl binary, turning self updates off")
	} else {
		path, err = findBinary(exec.LookPath)
		if err != nil {
			return nil, err
		}

		log.Debugf("found youtube-dl compatible binary at %q", path)
	}

	timeout := DefaultDownloadTimeout
	if cfg.Timeout > 0 {
		timeout = time.Duration(cfg.Timeout) * time.Minute
	}

	log.Debugf("download timeout: %d min(s)", int(timeout.Minutes()))

	ytdl := newYoutubeDl(path, timeout)

	// Make sure youtube-dl exists
	version, err := ytdl.exec(ctx, "--version")
	if err != nil {
		return nil, errors.Wrap(err, "could not find youtube-dl")
	}
	ytdl.rememberVersion(path, strings.TrimSpace(version))

	log.WithField("path", path).Infof("using %s %s", filepath.Base(path), strings.TrimSpace(version))

	if err := ytdl.ensureDependencies(ctx); err != nil {
		return nil, err
	}

	return ytdl, nil
}

// rememberVersion caches the --version output for one binary path.
func (dl *YoutubeDl) rememberVersion(path, version string) {
	dl.versionMu.Lock()
	defer dl.versionMu.Unlock()
	if dl.versions == nil {
		dl.versions = map[string]string{}
	}
	dl.versions[path] = version
}

// version returns the cached version of path, asking --version once if it is not known yet.
func (dl *YoutubeDl) version(path string) string {
	dl.versionMu.Lock()
	if version, ok := dl.versions[path]; ok {
		dl.versionMu.Unlock()
		return version
	}
	dl.versionMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if err != nil {
		return ""
	}
	version := strings.TrimSpace(string(out))
	dl.rememberVersion(path, version)
	return version
}

// Info describes the downloader dependency that runs: its binary, version and support tools.
func (dl *YoutubeDl) Info() model.DownloaderEvidence {
	binary := dl.Binary()
	dl.depsMu.Lock()
	deps := append([]string(nil), dl.deps...)
	dl.depsMu.Unlock()
	return model.DownloaderEvidence{
		Binary:         binary,
		Version:        dl.version(binary),
		Dependencies:   deps,
		TimeoutSeconds: int(dl.timeout / time.Second),
	}
}

// DownloadEvidence returns the dependency and actual argument list for one download without
// running it. The temporary output directory is shown as a placeholder, not a real path.
func (dl *YoutubeDl) DownloadEvidence(feedConfig *feed.Config, episode *model.Episode) model.DownloadEvidence {
	output := filepath.Join("<temporary>", fmt.Sprintf("%s.%s", episode.ID, downloadExtension(feedConfig)))
	return model.DownloadEvidence{
		Downloader: dl.Info(),
		Args:       buildArgs(feedConfig, episode, output),
	}
}

func downloadExtension(feedConfig *feed.Config) string {
	ext := "mp4"
	if feedConfig.Format == model.FormatAudio {
		ext = "mp3"
	}
	if feedConfig.Format == model.FormatCustom {
		ext = feedConfig.CustomFormat.Extension
	}
	return ext
}

func (dl *YoutubeDl) addDependency(dependency string) {
	if dependency == "" {
		return
	}
	dl.depsMu.Lock()
	dl.deps = append(dl.deps, dependency)
	dl.depsMu.Unlock()
}

func (dl *YoutubeDl) ensureDependencies(ctx context.Context) error {
	found := false

	if path, err := exec.LookPath("ffmpeg"); err == nil {
		found = true

		output, err := exec.CommandContext(ctx, path, "-version").CombinedOutput()
		if err != nil {
			return errors.Wrap(err, "could not get ffmpeg version")
		}
		dl.addDependency(toolDependency("ffmpeg", output))

		log.Infof("found ffmpeg: %s", output)
	}

	if path, err := exec.LookPath("avconv"); err == nil {
		found = true

		output, err := exec.CommandContext(ctx, path, "-version").CombinedOutput()
		if err != nil {
			return errors.Wrap(err, "could not get avconv version")
		}
		dl.addDependency(toolDependency("avconv", output))

		log.Infof("found avconv: %s", output)
	}

	if !found {
		return errors.New("either ffmpeg or avconv required to run Podsync")
	}

	return nil
}

// toolDependency names one support tool with the first line of its version output.
func toolDependency(name string, output []byte) string {
	line := strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0])
	if line == "" {
		return name
	}
	return name + " " + line
}

// PlaylistMetadata fetches a YouTube playlist's metadata by running youtube-dl with
// --playlist-items 0 (metadata only, no items) and -J (JSON output). It returns ErrTooManyRequests
// if the provider responded with HTTP 429.
func (dl *YoutubeDl) PlaylistMetadata(ctx context.Context, url string) (metadata PlaylistMetadata, err error) {
	log.Info("getting playlist metadata for: ", redact.Text(url))
	args := []string{
		"--playlist-items", "0",
		"-J",            // JSON output
		"-q",            // quiet mode
		"--no-warnings", // suppress warnings
		url,
	}
	output, err := dl.exec(ctx, args...)
	if err != nil {
		log.WithError(err).Errorf("youtube-dl error: %s", redact.Text(url))

		// YouTube might block host with HTTP Error 429: Too Many Requests
		if strings.Contains(output, "HTTP Error 429") {
			return PlaylistMetadata{}, ErrTooManyRequests
		}

		log.Error(redact.Text(output))
		return PlaylistMetadata{}, errors.New(output)
	}

	var playlistMetadata PlaylistMetadata
	if err := json.Unmarshal([]byte(output), &playlistMetadata); err != nil {
		return PlaylistMetadata{}, errors.Wrap(err, "failed to parse youtube-dl playlist metadata")
	}
	return playlistMetadata, nil
}

// Download runs youtube-dl to fetch episode's media into a private temporary directory, per
// feedConfig's format/quality/custom-format settings (see buildArgs), and returns it opened for
// reading. The returned ReadCloser's Close removes the temporary directory (see tempFile), so
// callers should always close it once done, including on error paths that received a non-nil
// reader. It returns ErrTooManyRequests if the provider responded with HTTP 429.
func (dl *YoutubeDl) Download(ctx context.Context, feedConfig *feed.Config, episode *model.Episode) (r io.ReadCloser, err error) {
	tmpDir, err := os.MkdirTemp("", "podsync-")
	if err != nil {
		return nil, errors.Wrap(err, "failed to get temp dir for download")
	}

	defer func() {
		if err != nil {
			err1 := os.RemoveAll(tmpDir)
			if err1 != nil {
				log.Errorf("could not remove temp dir: %v", err1)
			}
		}
	}()

	// filePath with YoutubeDl template format
	filePath := filepath.Join(tmpDir, fmt.Sprintf("%s.%s", episode.ID, "%(ext)s"))

	args := buildArgs(feedConfig, episode, filePath)

	output, err := dl.exec(ctx, args...)
	if err != nil {
		log.WithError(err).Errorf("youtube-dl error: %s", filePath)

		// YouTube might block host with HTTP Error 429: Too Many Requests
		if strings.Contains(output, "HTTP Error 429") {
			return nil, ErrTooManyRequests
		}

		log.Error(redact.Text(output))

		return nil, errors.New(output)
	}

	// filePath now with the final extension
	filePath = filepath.Join(tmpDir, fmt.Sprintf("%s.%s", episode.ID, downloadExtension(feedConfig)))
	f, err := os.Open(filePath)
	if err != nil {
		return nil, errors.Wrap(err, "failed to open downloaded file")
	}

	return &tempFile{File: f, dir: tmpDir}, nil
}

func (dl *YoutubeDl) exec(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, dl.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, dl.Binary(), args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return string(output), errors.Wrap(err, "failed to execute youtube-dl")
	}

	return string(output), nil
}

func buildArgs(feedConfig *feed.Config, episode *model.Episode, outputFilePath string) []string {
	var args []string

	switch feedConfig.Format {
	case model.FormatVideo:
		// Video, mp4, high by default

		format := "bestvideo[ext=mp4][vcodec^=avc1]+bestaudio[ext=m4a]/best[ext=mp4][vcodec^=avc1]/best[ext=mp4]/best"

		if feedConfig.Quality == model.QualityLow {
			format = "worstvideo[ext=mp4][vcodec^=avc1]+worstaudio[ext=m4a]/worst[ext=mp4][vcodec^=avc1]/worst[ext=mp4]/worst"
		} else if feedConfig.Quality == model.QualityHigh && feedConfig.MaxHeight > 0 {
			format = fmt.Sprintf("bestvideo[height<=%d][ext=mp4][vcodec^=avc1]+bestaudio[ext=m4a]/best[height<=%d][ext=mp4][vcodec^=avc1]/best[ext=mp4]/best", feedConfig.MaxHeight, feedConfig.MaxHeight)
		}

		args = append(args, "--format", format)

	case model.FormatAudio:
		// Audio, mp3, high by default
		format := "bestaudio"
		if feedConfig.Quality == model.QualityLow {
			format = "worstaudio"
		}

		args = append(args, "--extract-audio", "--audio-format", "mp3", "--format", format)

	default:
		args = append(args, "--audio-format", feedConfig.CustomFormat.Extension, "--format", feedConfig.CustomFormat.YouTubeDLFormat)
	}

	if isRumbleURL(episode.VideoURL) && !setsUserAgent(feedConfig.YouTubeDLArgs) {
		args = append(args, "--user-agent", RumbleUserAgent)
	}

	// Insert additional per-feed youtube-dl arguments
	args = append(args, feedConfig.YouTubeDLArgs...)

	args = append(args, "--output", outputFilePath, episode.VideoURL)
	return args
}

func isRumbleURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "rumble.com" || strings.HasSuffix(host, ".rumble.com")
}

// setsUserAgent reports whether per-feed arguments already choose a User-Agent, in which case the
// user's choice is kept rather than producing a command line with two.
func setsUserAgent(args []string) bool {
	for i, arg := range args {
		lower := strings.ToLower(arg)
		if lower == "--user-agent" || strings.HasPrefix(lower, "--user-agent=") {
			return true
		}
		if lower == "--add-header" && i+1 < len(args) && strings.HasPrefix(strings.ToLower(strings.TrimSpace(args[i+1])), "user-agent:") {
			return true
		}
		if strings.HasPrefix(lower, "--add-header=user-agent:") {
			return true
		}
	}
	return false
}
