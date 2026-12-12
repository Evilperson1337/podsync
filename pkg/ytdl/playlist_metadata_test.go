package ytdl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeYoutubeDl builds a YoutubeDl whose "youtube-dl" binary is a shell script printing output to
// stdout (and exiting non-zero if exitCode is non-zero), so PlaylistMetadata's parsing of that
// output can be tested without a real yt-dlp binary or network access.
func fakeYoutubeDl(t *testing.T, output string, exitCode int) *YoutubeDl {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell script as the fake binary")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "youtube-dl")
	content := fmt.Sprintf("#!/bin/sh\ncat <<'EOF'\n%s\nEOF\nexit %d\n", output, exitCode)
	require.NoError(t, os.WriteFile(script, []byte(content), 0755))
	return &YoutubeDl{path: script, timeout: 5 * time.Second}
}

func TestPlaylistMetadataParsesValidJSON(t *testing.T) {
	dl := fakeYoutubeDl(t, `{"id":"PL123","title":"My Playlist","thumbnails":[{"id":"0","url":"https://example.com/thumb.jpg"}]}`, 0)

	metadata, err := dl.PlaylistMetadata(context.Background(), "https://youtube.com/playlist?list=PL123")
	require.NoError(t, err)
	assert.Equal(t, "PL123", metadata.Id)
	assert.Equal(t, "My Playlist", metadata.Title)
	require.Len(t, metadata.Thumbnails, 1)
	assert.Equal(t, "https://example.com/thumb.jpg", metadata.Thumbnails[0].Url)
}

// TestPlaylistMetadataRejectsMalformedJSON is a regression test: PlaylistMetadata previously
// discarded the json.Unmarshal error, so malformed output from youtube-dl silently produced a
// zero-value PlaylistMetadata with a nil error instead of a reported failure.
func TestPlaylistMetadataRejectsMalformedJSON(t *testing.T) {
	dl := fakeYoutubeDl(t, `{not valid json`, 0)

	_, err := dl.PlaylistMetadata(context.Background(), "https://youtube.com/playlist?list=PL123")
	assert.Error(t, err)
}

func TestPlaylistMetadataTooManyRequests(t *testing.T) {
	dl := fakeYoutubeDl(t, "ERROR: HTTP Error 429: Too Many Requests", 1)

	_, err := dl.PlaylistMetadata(context.Background(), "https://youtube.com/playlist?list=PL123")
	assert.ErrorIs(t, err, ErrTooManyRequests)
}
