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
	return &YoutubeDl{path: script, timeout: 5 * time.Second}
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

// TestDownloadAndPlaylistMetadataRunConcurrently is a regression test: updateLock used to be a
// plain sync.Mutex shared by Download, PlaylistMetadata, and Update, which serialized every
// youtube-dl invocation process-wide and defeated Podsync's documented bounded-concurrency feed
// scheduling (see docs/runtime_architecture.md: "different feeds may run in parallel"). It must
// instead only serialize against Update, not against other downloads/lookups.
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

// TestUpdateWaitsForInFlightDownload confirms updateLock's exclusive side still works after
// switching Download/PlaylistMetadata to the shared (read) lock: Update must not start running the
// binary while a download holds the read lock.
func TestUpdateWaitsForInFlightDownload(t *testing.T) {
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

	updateDone := make(chan struct{})
	go func() {
		_ = dl.Update(context.Background())
		close(updateDone)
	}()

	// Update's own invocation of the fake binary would add a second "started" marker; a short,
	// generous wait confirms it has not (Update is blocked acquiring the exclusive lock). Unlike
	// the positive check above, this direction of assertion can only produce a false failure under
	// extreme scheduling delay, never mask the bug: a broken (non-exclusive) lock would make the
	// marker appear near-instantly.
	select {
	case <-updateDone:
		t.Fatal("Update must not run while a download holds the read lock")
	case <-time.After(200 * time.Millisecond):
	}
	require.Equal(t, 1, countStartedMarkers(markerDir), "Update must not have invoked the binary yet")

	release(t, markerDir)
	<-downloadDone
	<-updateDone
}
