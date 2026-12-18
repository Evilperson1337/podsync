package ytdl

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildArgs(t *testing.T) {
	tests := []struct {
		name         string
		format       model.Format
		customFormat feed.CustomFormat
		quality      model.Quality
		maxHeight    int
		output       string
		videoURL     string
		ytdlArgs     []string
		expect       []string
	}{
		{
			name:     "Audio unknown quality",
			format:   model.FormatAudio,
			output:   "/tmp/1",
			videoURL: "http://url",
			expect:   []string{"--extract-audio", "--audio-format", "mp3", "--format", "bestaudio", "--output", "/tmp/1", "http://url"},
		},
		{
			name:     "Audio low quality",
			format:   model.FormatAudio,
			quality:  model.QualityLow,
			output:   "/tmp/1",
			videoURL: "http://url",
			expect:   []string{"--extract-audio", "--audio-format", "mp3", "--format", "worstaudio", "--output", "/tmp/1", "http://url"},
		},
		{
			name:     "Audio best quality",
			format:   model.FormatAudio,
			quality:  model.QualityHigh,
			output:   "/tmp/1",
			videoURL: "http://url",
			expect:   []string{"--extract-audio", "--audio-format", "mp3", "--format", "bestaudio", "--output", "/tmp/1", "http://url"},
		},
		{
			name:     "Video unknown quality",
			format:   model.FormatVideo,
			output:   "/tmp/1",
			videoURL: "http://url",
			expect:   []string{"--format", "bestvideo[ext=mp4][vcodec^=avc1]+bestaudio[ext=m4a]/best[ext=mp4][vcodec^=avc1]/best[ext=mp4]/best", "--output", "/tmp/1", "http://url"},
		},
		{
			name:      "Video unknown quality with maxheight",
			format:    model.FormatVideo,
			maxHeight: 720,
			output:    "/tmp/1",
			videoURL:  "http://url",
			expect:    []string{"--format", "bestvideo[ext=mp4][vcodec^=avc1]+bestaudio[ext=m4a]/best[ext=mp4][vcodec^=avc1]/best[ext=mp4]/best", "--output", "/tmp/1", "http://url"},
		},
		{
			name:     "Video low quality",
			format:   model.FormatVideo,
			quality:  model.QualityLow,
			output:   "/tmp/2",
			videoURL: "http://url",
			expect:   []string{"--format", "worstvideo[ext=mp4][vcodec^=avc1]+worstaudio[ext=m4a]/worst[ext=mp4][vcodec^=avc1]/worst[ext=mp4]/worst", "--output", "/tmp/2", "http://url"},
		},
		{
			name:      "Video low quality with maxheight",
			format:    model.FormatVideo,
			quality:   model.QualityLow,
			maxHeight: 720,
			output:    "/tmp/2",
			videoURL:  "http://url",
			expect:    []string{"--format", "worstvideo[ext=mp4][vcodec^=avc1]+worstaudio[ext=m4a]/worst[ext=mp4][vcodec^=avc1]/worst[ext=mp4]/worst", "--output", "/tmp/2", "http://url"},
		},
		{
			name:     "Video high quality",
			format:   model.FormatVideo,
			quality:  model.QualityHigh,
			output:   "/tmp/2",
			videoURL: "http://url1",
			expect:   []string{"--format", "bestvideo[ext=mp4][vcodec^=avc1]+bestaudio[ext=m4a]/best[ext=mp4][vcodec^=avc1]/best[ext=mp4]/best", "--output", "/tmp/2", "http://url1"},
		},
		{
			name:      "Video high quality with maxheight",
			format:    model.FormatVideo,
			quality:   model.QualityHigh,
			maxHeight: 1024,
			output:    "/tmp/2",
			videoURL:  "http://url1",
			expect:    []string{"--format", "bestvideo[height<=1024][ext=mp4][vcodec^=avc1]+bestaudio[ext=m4a]/best[height<=1024][ext=mp4][vcodec^=avc1]/best[ext=mp4]/best", "--output", "/tmp/2", "http://url1"},
		},
		{
			name:     "Video high quality with custom youtube-dl arguments",
			format:   model.FormatVideo,
			quality:  model.QualityHigh,
			output:   "/tmp/2",
			videoURL: "http://url1",
			ytdlArgs: []string{"--write-sub", "--embed-subs", "--sub-lang", "en,en-US,en-GB"},
			expect:   []string{"--format", "bestvideo[ext=mp4][vcodec^=avc1]+bestaudio[ext=m4a]/best[ext=mp4][vcodec^=avc1]/best[ext=mp4]/best", "--write-sub", "--embed-subs", "--sub-lang", "en,en-US,en-GB", "--output", "/tmp/2", "http://url1"},
		},
		{
			name:         "Custom format",
			format:       model.FormatCustom,
			customFormat: feed.CustomFormat{YouTubeDLFormat: "bestaudio[ext=m4a]", Extension: "m4a"},
			quality:      model.QualityHigh,
			output:       "/tmp/2",
			videoURL:     "http://url1",
			expect:       []string{"--audio-format", "m4a", "--format", "bestaudio[ext=m4a]", "--output", "/tmp/2", "http://url1"},
		},
		{
			name:     "Rumble gets Podsync user agent",
			format:   model.FormatAudio,
			output:   "/tmp/3",
			videoURL: "https://rumble.com/v7abc-title.html",
			expect:   []string{"--extract-audio", "--audio-format", "mp3", "--format", "bestaudio", "--user-agent", RumbleUserAgent, "--output", "/tmp/3", "https://rumble.com/v7abc-title.html"},
		},
		{
			name:     "Rumble keeps user-supplied user agent",
			format:   model.FormatAudio,
			output:   "/tmp/3",
			videoURL: "https://rumble.com/v7abc-title.html",
			ytdlArgs: []string{"--add-header", "User-Agent: custom"},
			expect:   []string{"--extract-audio", "--audio-format", "mp3", "--format", "bestaudio", "--add-header", "User-Agent: custom", "--output", "/tmp/3", "https://rumble.com/v7abc-title.html"},
		},
		{
			name:     "Lookalike host is not Rumble",
			format:   model.FormatAudio,
			output:   "/tmp/3",
			videoURL: "https://notrumble.com/v7abc",
			expect:   []string{"--extract-audio", "--audio-format", "mp3", "--format", "bestaudio", "--output", "/tmp/3", "https://notrumble.com/v7abc"},
		},
	}

	for _, tst := range tests {
		t.Run(tst.name, func(t *testing.T) {
			result := buildArgs(&feed.Config{
				Format:        tst.format,
				Quality:       tst.quality,
				CustomFormat:  tst.customFormat,
				MaxHeight:     tst.maxHeight,
				YouTubeDLArgs: tst.ytdlArgs,
			}, &model.Episode{
				VideoURL: tst.videoURL,
			}, tst.output)

			assert.EqualValues(t, tst.expect, result)
		})
	}
}

func TestSetsUserAgent(t *testing.T) {
	assert.True(t, setsUserAgent([]string{"--user-agent", "x"}))
	assert.True(t, setsUserAgent([]string{"--user-agent=x"}))
	assert.True(t, setsUserAgent([]string{"--add-header", "user-agent:x"}))
	assert.True(t, setsUserAgent([]string{"--add-header=User-Agent:x"}))
	assert.False(t, setsUserAgent([]string{"--add-header", "Referer:x"}))
	assert.False(t, setsUserAgent([]string{"--add-header"}))
	assert.False(t, setsUserAgent(nil))
}

func TestFindBinary(t *testing.T) {
	lookup := func(available ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, a := range available {
				if a == name {
					return "/usr/bin/" + name, nil
				}
			}
			return "", exec.ErrNotFound
		}
	}

	path, err := findBinary(lookup("yt-dlp", "youtube-dl"))
	assert.NoError(t, err)
	assert.Equal(t, "/usr/bin/yt-dlp", path, "yt-dlp is preferred when both are installed")

	path, err = findBinary(lookup("youtube-dl"))
	assert.NoError(t, err)
	assert.Equal(t, "/usr/bin/youtube-dl", path, "youtube-dl still works, e.g. in the Docker image")

	_, err = findBinary(lookup())
	assert.ErrorContains(t, err, "install yt-dlp or set downloader.custom_binary")
}

func TestDownloadEvidenceIncludesBinaryVersionAndArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell script as the fake binary")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "yt-dlp")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo 2026.12.12; fi\n"), 0755))
	dl := newYoutubeDl(script, 5*time.Second)
	evidence := dl.DownloadEvidence(&feed.Config{
		Format: model.FormatAudio, Quality: model.QualityLow, YouTubeDLArgs: []string{"--embed-subs"},
	}, &model.Episode{ID: "ep-1", VideoURL: "https://video.example/watch?v=1"})
	assert.Equal(t, script, evidence.Downloader.Binary)
	assert.Equal(t, "2026.12.12", evidence.Downloader.Version)
	assert.Equal(t, 5, evidence.Downloader.TimeoutSeconds)
	assert.Equal(t, []string{
		"--extract-audio", "--audio-format", "mp3", "--format", "worstaudio", "--embed-subs",
		"--output", filepath.Join("<temporary>", "ep-1.mp3"), "https://video.example/watch?v=1",
	}, evidence.Args)
}
