package ytdl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/stretchr/testify/require"
)

// blockingYoutubeDl builds a YoutubeDl whose fake binary, on each invocation, creates a uniquely
// named "started-<pid>" marker file in markerDir and then blocks until a "release" file appears in
// the same directory. This lets a test prove two invocations overlapped without relying on sleeps
// or timing assertions for the positive case: if two "started" markers can both appear before
// "release" is created, the invocations ran concurrently rather than one waiting for the other.
func blockingYoutubeDl(t *testing.T, markerDir string) *YoutubeDl {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell script as the fake binary")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "youtube-dl")
	content := fmt.Sprintf(`#!/bin/sh
touch "%s/started-$$"
while [ ! -f "%s/release" ]; do sleep 0.01; done
echo '{"id":"x"}'
`, markerDir, markerDir)
	require.NoError(t, os.WriteFile(script, []byte(content), 0755))
	return newYoutubeDl(script, 5*time.Second)
}

func countStartedMarkers(dir string) int {
	entries, _ := os.ReadDir(dir)
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "started-") {
			n++
		}
	}
	return n
}

func release(t *testing.T, markerDir string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(markerDir, "release"), nil, 0644))
}

// TestDownloadAndPlaylistMetadataRunConcurrently is a regression test: a lock once serialized every
// youtube-dl invocation process-wide and defeated Podsync's documented bounded-concurrency feed
// scheduling (see docs/runtime_architecture.md: "different feeds may run in parallel").
func TestDownloadAndPlaylistMetadataRunConcurrently(t *testing.T) {
	markerDir := t.TempDir()
	dl := blockingYoutubeDl(t, markerDir)

	done := make(chan struct{}, 2)
	go func() {
		_, _ = dl.PlaylistMetadata(context.Background(), "https://youtube.com/playlist?list=PL1")
		done <- struct{}{}
	}()
	go func() {
		rc, err := dl.Download(context.Background(), &feed.Config{Format: model.FormatVideo}, &model.Episode{ID: "e1", VideoURL: "https://youtube.com/watch?v=x"})
		if err == nil {
			_ = rc.Close()
		}
		done <- struct{}{}
	}()

	// Poll (bounded, generous) until both invocations are simultaneously blocked in their fake
	// binary. This can only time out and fail if they were serialized (the regression this test
	// guards against); it cannot pass spuriously due to scheduling.
	deadline := time.Now().Add(5 * time.Second)
	for countStartedMarkers(markerDir) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	require.Equal(t, 2, countStartedMarkers(markerDir), "both calls must be running concurrently, not serialized")

	release(t, markerDir)
	<-done
	<-done
}

// TestUseBinaryDoesNotWaitForDownloads: the Engine Room switches binaries while a download runs.
// The switch returns at once, the running download keeps its binary, and the next call runs the
// new one.
func TestUseBinaryDoesNotWaitForDownloads(t *testing.T) {
	markerDir := t.TempDir()
	dl := blockingYoutubeDl(t, markerDir)

	downloadDone := make(chan struct{})
	go func() {
		rc, err := dl.Download(context.Background(), &feed.Config{Format: model.FormatVideo}, &model.Episode{ID: "e1", VideoURL: "https://youtube.com/watch?v=x"})
		if err == nil {
			_ = rc.Close()
		}
		close(downloadDone)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for countStartedMarkers(markerDir) < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	require.Equal(t, 1, countStartedMarkers(markerDir), "the download must be running")

	next := filepath.Join(t.TempDir(), "yt-dlp")
	require.NoError(t, os.WriteFile(next, []byte("#!/bin/sh\necho '{\"id\":\"next\"}'\n"), 0755))
	dl.UseBinary(next)
	require.Equal(t, next, dl.Binary())

	metadata, err := dl.PlaylistMetadata(context.Background(), "https://youtube.com/playlist?list=PL1")
	require.NoError(t, err, "the new binary runs while the old one is still downloading")
	require.Equal(t, "next", metadata.Id)
	select {
	case <-downloadDone:
		t.Fatal("the running download must keep going with its own binary")
	default:
	}

	release(t, markerDir)
	<-downloadDone
}
