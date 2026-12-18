package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/ytdl"
)

type evidenceDownloader struct {
	mu       sync.Mutex
	content  map[string]string
	failures map[string]error
	evidence model.DownloadEvidence
}

func (d *evidenceDownloader) Download(_ context.Context, _ *feed.Config, episode *model.Episode) (io.ReadCloser, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.failures[episode.ID]; err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader(d.content[episode.ID])), nil
}

func (d *evidenceDownloader) PlaylistMetadata(context.Context, string) (ytdl.PlaylistMetadata, error) {
	return ytdl.PlaylistMetadata{}, nil
}

func (d *evidenceDownloader) DownloadEvidence(*feed.Config, *model.Episode) model.DownloadEvidence {
	return d.evidence
}

func newEvidenceManager(t *testing.T, cfg *feed.Config, downloader Downloader) (*Manager, *mgmtstore.Store) {
	t.Helper()
	store, _, err := mgmtstore.Open(context.Background(), filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	manager := &Manager{
		hostname:   "https://podsync.test",
		downloader: downloader,
		db:         newTestDB(t),
		fs:         newTestLocalStorage(t),
		history:    store,
		feeds:      map[string]*feed.Config{cfg.ID: cfg},
		buildFeed: func(context.Context, *feed.Config) (*model.Feed, error) {
			return &model.Feed{ID: cfg.ID, Title: "Show", ItemURL: "https://example.com/show", Format: cfg.Format, Episodes: []*model.Episode{{
				ID:          "ep-1",
				Title:       "Episode One",
				Description: "Description",
				VideoURL:    "https://video.example/watch?v=1&key=SYNTHETIC-VIDEO-SECRET",
				PubDate:     time.Date(2026, 1, 2, 14, 0, 0, 0, time.UTC),
				Status:      model.EpisodeNew,
			}}}, nil
		},
	}
	return manager, store
}

func evidenceRows(t *testing.T, store *mgmtstore.Store) []mgmtstore.ExecutionEvidence {
	t.Helper()
	rows, err := store.EpisodeEvidence(context.Background(), "show", "ep-1")
	require.NoError(t, err)
	return rows
}

func decodeEvidence(t *testing.T, row mgmtstore.ExecutionEvidence) model.Evidence {
	t.Helper()
	var payload model.Evidence
	require.NoError(t, json.Unmarshal(row.Payload, &payload))
	return payload
}

func TestDownloadEvidenceIsHistoricalRedactedAndCorrelated(t *testing.T) {
	ctx := context.Background()
	cfg := &feed.Config{
		ID:            "show",
		URL:           "https://youtube.com/channel/show?key=SYNTHETIC-FEED-SECRET",
		Format:        model.FormatAudio,
		Quality:       model.QualityHigh,
		MaxHeight:     720,
		YouTubeDLArgs: []string{"--add-header", "Authorization: Bearer SYNTHETIC-HEADER-SECRET", "--password", "SYNTHETIC-ARG-SECRET"},
		Filters:       feed.Filters{Title: "Episode", MaxDuration: 3600},
		PageSize:      10,
		PlaylistSort:  model.SortingDesc,
	}
	downloader := &evidenceDownloader{
		content: map[string]string{"ep-1": "audio-two"},
		failures: map[string]error{
			"ep-1": errors.New("network timeout: GET https://api.example/v?key=SYNTHETIC-ERROR-SECRET failed"),
		},
		evidence: model.DownloadEvidence{
			Downloader: model.DownloaderEvidence{Binary: "/opt/yt-dlp", Version: "2026.12.12", Dependencies: []string{"ffmpeg 6.1"}, TimeoutSeconds: 600},
			Args: []string{
				"--extract-audio", "--audio-format", "mp3", "--format", "bestaudio",
				"--password", "SYNTHETIC-ARG-SECRET",
				"--add-header", "Authorization: Bearer SYNTHETIC-HEADER-SECRET",
				"https://video.example/watch?v=1&key=SYNTHETIC-VIDEO-SECRET",
			},
		},
	}
	manager, store := newEvidenceManager(t, cfg, downloader)

	_, err := manager.UpdateWithSummary(ctx, cfg)
	require.NoError(t, err)

	rows := evidenceRows(t, store)
	require.Len(t, rows, 1)
	assert.Equal(t, "download", rows[0].Kind)
	assert.Equal(t, "failed", rows[0].Outcome)
	assert.NotContains(t, string(rows[0].Payload), "SYNTHETIC", "no secret is stored in evidence")
	payload := decodeEvidence(t, rows[0])
	require.NotNil(t, payload.Download)
	d := payload.Download
	assert.Equal(t, "failed", payload.Outcome)
	assert.Equal(t, model.FailureCategoryNetwork, payload.FailureCategory)
	assert.Equal(t, model.ReasonDownloadFailed, payload.ReasonCode)
	assert.Contains(t, payload.Error, "https://api.example/v?…")
	assert.Equal(t, "/opt/yt-dlp", d.Downloader.Binary)
	assert.Equal(t, "2026.12.12", d.Downloader.Version)
	assert.Equal(t, []string{"ffmpeg 6.1"}, d.Downloader.Dependencies)
	assert.Equal(t, 600, d.Downloader.TimeoutSeconds)
	assert.Contains(t, d.Args, "--format")
	assert.Contains(t, d.Args, "bestaudio")
	assert.Contains(t, d.Args, "***")
	assert.Equal(t, "https://video.example/watch?…", d.Args[len(d.Args)-1])
	assert.Equal(t, "show", d.Settings.FeedID)
	assert.Equal(t, "youtube", d.Settings.Provider)
	assert.Equal(t, "https://youtube.com/channel/show?…", d.Settings.SourceURL)
	assert.Equal(t, "https://video.example/watch?…", d.Settings.MediaURL)
	assert.Equal(t, "audio", d.Settings.Format)
	assert.Equal(t, "high", d.Settings.Quality)
	assert.Equal(t, 720, d.Settings.MaxHeight)
	assert.Equal(t, []string{"--add-header", "Authorization: ***", "--password", "***"}, d.Settings.YouTubeDLArgs)
	assert.Equal(t, "Episode", d.Settings.Filters.Title)
	assert.Equal(t, int64(3600), d.Settings.Filters.MaxDuration)
	assert.Equal(t, 10, d.Settings.PageSize)
	assert.Equal(t, "desc", d.Settings.PlaylistSort)

	decisions, err := store.EpisodeDecisions(ctx, "show", "ep-1")
	require.NoError(t, err)
	var failed *mgmtstore.EpisodeDecision
	for i := range decisions {
		if decisions[i].ReasonCode == model.ReasonDownloadFailed {
			failed = &decisions[i]
		}
	}
	require.NotNil(t, failed)
	assert.Equal(t, rows[0].ExecutionID, failed.ExecutionID, "the decision and evidence share the run execution ID")
	events, err := store.ExecutionHistory(ctx, rows[0].ExecutionID)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "started", events[0].Event)
	assert.Equal(t, "succeeded", events[1].Event)
	byExecution, err := store.ExecutionEvidence(ctx, rows[0].ExecutionID)
	require.NoError(t, err)
	require.Len(t, byExecution, 1)

	// Editing the feed configuration later does not rewrite historical evidence.
	firstPayload := string(rows[0].Payload)
	cfg.Format = model.FormatVideo
	cfg.Quality = model.QualityLow
	cfg.MaxHeight = 0
	cfg.URL = "https://youtube.com/channel/changed?key=SYNTHETIC-NEW-SECRET"
	cfg.YouTubeDLArgs = nil
	cfg.Filters = feed.Filters{Title: "Episode", NotTitle: "skip"}

	rows = evidenceRows(t, store)
	require.Len(t, rows, 1)
	assert.Equal(t, firstPayload, string(rows[0].Payload), "stored evidence keeps the settings from that attempt")

	// A later successful download records its own evidence with the current settings.
	downloader.failures = map[string]error{}
	_, err = manager.UpdateWithSummary(ctx, cfg)
	require.NoError(t, err)
	rows = evidenceRows(t, store)
	require.Len(t, rows, 2)
	assert.Equal(t, "succeeded", rows[1].Outcome)
	assert.NotContains(t, string(rows[1].Payload), "SYNTHETIC")
	success := decodeEvidence(t, rows[1])
	require.NotNil(t, success.Download)
	assert.Equal(t, "video", success.Download.Settings.Format)
	assert.Equal(t, "low", success.Download.Settings.Quality)
	assert.Equal(t, "https://youtube.com/channel/changed?…", success.Download.Settings.SourceURL)
	assert.Equal(t, "skip", success.Download.Settings.Filters.NotTitle)
	assert.Equal(t, "/opt/yt-dlp", success.Download.Downloader.Binary)
	assert.Equal(t, "2026.12.12", success.Download.Downloader.Version)

	decisions, err = store.EpisodeDecisions(ctx, "show", "ep-1")
	require.NoError(t, err)
	var downloaded *mgmtstore.EpisodeDecision
	for i := range decisions {
		if decisions[i].ReasonCode == "downloaded" {
			downloaded = &decisions[i]
		}
	}
	require.NotNil(t, downloaded)
	assert.Equal(t, rows[1].ExecutionID, downloaded.ExecutionID)
	assert.NotEqual(t, rows[0].ExecutionID, rows[1].ExecutionID)
}

func TestPostDownloadHookFailureIsTraceableAndRedacted(t *testing.T) {
	const hookSecret = "SYNTHETIC-HOOK-SECRET"
	cfg := &feed.Config{
		ID: "show", URL: "https://youtube.com/channel/show", Format: model.FormatAudio, PageSize: 10,
		PostEpisodeDownload: []*feed.ExecHook{
			{
				Name:    "notify",
				Command: []string{os.Args[0], "-test.run=TestUpdateHookHelperProcess", "--", "fail:webhook https://hook.example/notify?token=" + hookSecret},
				Timeout: 5,
			},
			{
				Command: []string{os.Args[0], "-test.run=TestUpdateHookHelperProcess", "--", "stdout:second"},
				Timeout: 5,
			},
		},
	}
	downloader := &evidenceDownloader{content: map[string]string{"ep-1": "audio"}}
	manager, store := newEvidenceManager(t, cfg, downloader)
	logHook := logtest.NewGlobal()
	t.Cleanup(logHook.Reset)

	_, err := manager.UpdateWithSummary(context.Background(), cfg)
	require.NoError(t, err)

	stored, err := manager.db.GetEpisode(context.Background(), "show", "ep-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodePublished, stored.Status)
	assert.Equal(t, "downloaded", stored.ReasonCode)
	assert.Empty(t, stored.FailureCategory, "a hook failure does not fail the episode")

	rows := evidenceRows(t, store)
	require.Len(t, rows, 3, "one download and two hooks")
	assert.Equal(t, "download", rows[0].Kind)
	assert.Equal(t, "hook", rows[1].Kind)
	assert.Equal(t, "hook", rows[2].Kind)
	for _, row := range rows {
		assert.NotContains(t, string(row.Payload), hookSecret)
	}
	failedHook := decodeEvidence(t, rows[1])
	require.NotNil(t, failedHook.Hook)
	h := failedHook.Hook
	assert.Equal(t, "post_episode_download", h.List)
	assert.Equal(t, 0, h.Index)
	assert.Equal(t, "notify", h.Name)
	assert.Equal(t, "direct", h.Mode)
	assert.Equal(t, 5, h.TimeoutSeconds)
	assert.Equal(t, "failed", h.Outcome)
	assert.Equal(t, model.FailureCategoryHook, failedHook.FailureCategory)
	assert.Equal(t, model.ReasonHookFailed, failedHook.ReasonCode)
	assert.Contains(t, failedHook.Error, "https://hook.example/notify?…")
	successHook := decodeEvidence(t, rows[2])
	require.NotNil(t, successHook.Hook)
	assert.Equal(t, 1, successHook.Hook.Index)
	assert.Equal(t, "succeeded", successHook.Hook.Outcome)

	decisions, err := store.EpisodeDecisions(context.Background(), "show", "ep-1")
	require.NoError(t, err)
	var downloaded, hookFailed *mgmtstore.EpisodeDecision
	for i := range decisions {
		switch decisions[i].ReasonCode {
		case "downloaded":
			downloaded = &decisions[i]
		case model.ReasonHookFailed:
			hookFailed = &decisions[i]
		}
	}
	require.NotNil(t, downloaded)
	require.NotNil(t, hookFailed, "a hook failure is recorded as a decision")
	assert.Equal(t, model.FailureCategoryHook, hookFailed.FailureCategory)
	assert.Equal(t, model.DecisionSourceError, hookFailed.Source)
	assert.Contains(t, hookFailed.Reason, "post_episode_download hook 1 failed")
	assert.NotContains(t, hookFailed.Reason, hookSecret)
	assert.Equal(t, rows[0].ExecutionID, hookFailed.ExecutionID)
	assert.Equal(t, rows[0].ExecutionID, downloaded.ExecutionID)
	for _, entry := range logHook.AllEntries() {
		assert.NotContains(t, entry.Message, hookSecret)
		for _, value := range entry.Data {
			assert.NotContains(t, fmt.Sprint(value), hookSecret)
		}
	}
}

func TestErrorHookFailureIsTraceableWithoutChangingEpisodeFailure(t *testing.T) {
	const hookSecret = "SYNTHETIC-ERROR-HOOK-SECRET"
	cfg := &feed.Config{
		ID: "show", URL: "https://youtube.com/channel/show", Format: model.FormatAudio, PageSize: 10,
		OnEpisodeDownloadError: []*feed.ExecHook{{
			Name:    "alert",
			Command: []string{os.Args[0], "-test.run=TestUpdateHookHelperProcess", "--", "fail:alert failed https://hook.example/alert?token=" + hookSecret},
			Timeout: 3,
		}},
	}
	downloader := &evidenceDownloader{
		content:  map[string]string{"ep-1": "audio"},
		failures: map[string]error{"ep-1": errors.New("network timeout")},
	}
	manager, store := newEvidenceManager(t, cfg, downloader)

	_, err := manager.UpdateWithSummary(context.Background(), cfg)
	require.NoError(t, err)

	stored, err := manager.db.GetEpisode(context.Background(), "show", "ep-1")
	require.NoError(t, err)
	assert.Equal(t, model.EpisodeError, stored.Status)
	assert.Equal(t, model.ReasonDownloadFailed, stored.ReasonCode)
	assert.Equal(t, model.FailureCategoryNetwork, stored.FailureCategory, "the download failure keeps its category")

	rows := evidenceRows(t, store)
	require.Len(t, rows, 2)
	assert.Equal(t, "download", rows[0].Kind)
	assert.Equal(t, "hook", rows[1].Kind)
	hookEvidence := decodeEvidence(t, rows[1])
	require.NotNil(t, hookEvidence.Hook)
	assert.Equal(t, "on_episode_download_error", hookEvidence.Hook.List)
	assert.Equal(t, "alert", hookEvidence.Hook.Name)
	assert.Equal(t, "direct", hookEvidence.Hook.Mode)
	assert.Equal(t, 3, hookEvidence.Hook.TimeoutSeconds)
	assert.NotContains(t, string(rows[1].Payload), hookSecret)

	decisions, err := store.EpisodeDecisions(context.Background(), "show", "ep-1")
	require.NoError(t, err)
	var hookFailed *mgmtstore.EpisodeDecision
	for i := range decisions {
		if decisions[i].ReasonCode == model.ReasonHookFailed {
			hookFailed = &decisions[i]
		}
	}
	require.NotNil(t, hookFailed)
	assert.Equal(t, model.FailureCategoryHook, hookFailed.FailureCategory)
	assert.NotContains(t, hookFailed.Reason, hookSecret)
	assert.Equal(t, rows[1].ExecutionID, hookFailed.ExecutionID)
	assert.Equal(t, rows[0].ExecutionID, hookFailed.ExecutionID, "download and hook evidence share the execution ID")
}

func TestHooksRunSequentiallyInConfigurationOrder(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fail    bool
		list    string
		hooks   func(file string) []*feed.ExecHook
		wantLog []string
	}{
		{
			name: "post-download hooks",
			list: "post_episode_download",
			hooks: func(file string) []*feed.ExecHook {
				return []*feed.ExecHook{
					helperHook("sleepappend|200|" + file + "|post-one"),
					helperHook("append|" + file + "|post-two"),
				}
			},
			wantLog: []string{"post-one", "post-two"},
		},
		{
			name: "download-error hooks",
			fail: true,
			list: "on_episode_download_error",
			hooks: func(file string) []*feed.ExecHook {
				return []*feed.ExecHook{
					helperHook("sleepappend|200|" + file + "|error-one"),
					helperHook("append|" + file + "|error-two"),
				}
			},
			wantLog: []string{"error-one", "error-two"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "order.txt")
			cfg := &feed.Config{ID: "show", URL: "https://youtube.com/channel/show", Format: model.FormatAudio, PageSize: 10}
			if tc.fail {
				cfg.OnEpisodeDownloadError = tc.hooks(file)
			} else {
				cfg.PostEpisodeDownload = tc.hooks(file)
			}
			downloader := &evidenceDownloader{content: map[string]string{"ep-1": "audio"}}
			if tc.fail {
				downloader.failures = map[string]error{"ep-1": errors.New("download failed")}
			}
			manager := &Manager{
				hostname:   "https://podsync.test",
				downloader: downloader,
				db:         newTestDB(t),
				fs:         newTestLocalStorage(t),
				feeds:      map[string]*feed.Config{cfg.ID: cfg},
				buildFeed: func(context.Context, *feed.Config) (*model.Feed, error) {
					return &model.Feed{ID: cfg.ID, Title: "Show", Episodes: []*model.Episode{{
						ID: "ep-1", Title: "Episode One", VideoURL: "https://video.example/1", Status: model.EpisodeNew,
						PubDate: time.Date(2026, 1, 2, 14, 0, 0, 0, time.UTC),
					}}}, nil
				},
			}
			_, err := manager.UpdateWithSummary(context.Background(), cfg)
			require.NoError(t, err, "history is optional and hook failures do not fail the run")
			data, err := os.ReadFile(file)
			require.NoError(t, err)
			assert.Equal(t, strings.Join(tc.wantLog, "\n")+"\n", string(data))
		})
	}
}

func helperHook(target string) *feed.ExecHook {
	return &feed.ExecHook{
		Command: []string{os.Args[0], "-test.run=TestUpdateHookHelperProcess", "--", target},
		Timeout: 10,
	}
}

func TestUpdateHookHelperProcess(t *testing.T) {
	sep := -1
	for i, arg := range os.Args {
		if arg == "--" {
			sep = i
			break
		}
	}
	if sep == -1 || sep+1 >= len(os.Args) {
		return
	}
	target := os.Args[sep+1]
	appendLine := func(path, line string) {
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			fmt.Fprint(os.Stderr, err.Error())
			os.Exit(1)
		}
		defer file.Close()
		if _, err := fmt.Fprintln(file, line); err != nil {
			os.Exit(1)
		}
	}
	parts := strings.Split(target, "|")
	switch {
	case strings.HasPrefix(target, "fail:"):
		fmt.Fprint(os.Stderr, strings.TrimPrefix(target, "fail:"))
		os.Exit(1)
	case strings.HasPrefix(target, "stdout:"):
		fmt.Fprint(os.Stdout, strings.TrimPrefix(target, "stdout:"))
		os.Exit(0)
	case strings.HasPrefix(target, "append|"):
		appendLine(parts[1], parts[2])
		os.Exit(0)
	case strings.HasPrefix(target, "sleepappend|"):
		ms, err := strconv.Atoi(parts[1])
		if err != nil || len(parts) < 4 {
			os.Exit(2)
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		appendLine(parts[2], parts[3])
		os.Exit(0)
	default:
		os.Exit(2)
	}
}
