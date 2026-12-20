package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/override"
	"github.com/mxpv/podsync/services/update"
)

func TestEpisodeTraceOrdersEveryRecordOldestFirst(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	later := func(minutes int) time.Time { return at.Add(time.Duration(minutes) * time.Minute) }
	decided := later(30)
	finished := later(40)
	trace := episodeTrace("ep",
		[]mgmtstore.ExecutionEvent{
			{ExecutionID: "run-1", Event: "started", RecordedAt: at},
			{ExecutionID: "run-1", Event: "failed", Detail: "feed update failed", RecordedAt: at},
			{ExecutionID: "run-2", Event: "started", RecordedAt: later(50)},
			{ExecutionID: "run-2", Event: "succeeded", RecordedAt: later(51)},
		},
		// Newest first, as the store returns them; both share the run's start instant.
		[]mgmtstore.EpisodeDecision{
			{ExecutionID: "run-2", ReasonCode: "downloaded", Reason: "episode media downloaded successfully", Source: "automatic_detection", RecordedAt: later(51)},
			{ExecutionID: "run-1", ReasonCode: "download_failed", Reason: "GET https://x.test/v?key=SECRET failed", Source: "error", RecordedAt: at},
			{ExecutionID: "run-1", ReasonCode: "downloading", Reason: "episode selected for download", Source: "automatic_detection", RecordedAt: at},
		},
		nil,
		[]mgmtstore.Review{
			{Target: override.Target{FeedID: "show", EpisodeID: "ep"}, Field: override.FieldTitle, CandidateValue: "Better title", Status: "approved", ProposedAt: later(20), DecidedAt: &decided, DecidedBy: "josh"},
			{Target: override.Target{FeedID: "show", EpisodeID: "other"}, Field: override.FieldTitle, CandidateValue: "Not this one", Status: "pending", ProposedAt: later(21)},
		},
		[]update.SignatureJob{
			{Kind: update.SignatureJobRecover, EpisodeID: "ep", State: update.SignatureJobFailed, Error: "recovery failed", FinishedAt: &finished},
			{Kind: update.SignatureJobScan, State: update.SignatureJobDone, FinishedAt: &finished, Results: []update.EpisodeSignatureResult{{EpisodeID: "other"}}},
			{Kind: update.SignatureJobRecover, EpisodeID: "ep", State: update.SignatureJobRunning},
		},
	)

	got := traceSteps(trace)
	assert.Equal(t, []string{
		"run:started", "decision:downloading", "decision:download_failed", "run:failed",
		"review:proposed", "review:approved", "job:failed",
		"run:started", "decision:downloaded", "run:succeeded",
	}, got, "a run's start leads and its outcome trails its decisions at the same instant")
	assert.False(t, trace.Truncated)
	assert.Equal(t, "GET https://x.test/v?… failed", trace.Entries[2].Reason, "a URL query can hold an API key")
	assert.Equal(t, "run-1", trace.Entries[2].ExecutionID)
	assert.Equal(t, "title", trace.Entries[5].Field)
	assert.Equal(t, "josh", trace.Entries[5].Actor)
	assert.Equal(t, update.SignatureJobRecover, trace.Entries[6].JobKind)
}

func TestEpisodeTraceIsEmptyWithoutHistory(t *testing.T) {
	trace := episodeTrace("ep", nil, nil, nil, nil, nil)
	require.NotNil(t, trace.Entries, "an empty trace is an empty list, not null")
	assert.Empty(t, trace.Entries)
	data, err := json.Marshal(trace)
	require.NoError(t, err)
	assert.JSONEq(t, `{"entries":[],"truncated":false}`, string(data))
}

func TestEpisodeTraceKeepsTheNewestEntries(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var decisions []mgmtstore.EpisodeDecision
	for i := maxTraceEntries + 5; i > 0; i-- {
		decisions = append(decisions, mgmtstore.EpisodeDecision{ReasonCode: "excluded_by_pattern", RecordedAt: at.Add(time.Duration(i) * time.Hour)})
	}
	trace := episodeTrace("ep", nil, decisions, nil, nil, nil)
	assert.True(t, trace.Truncated)
	require.Len(t, trace.Entries, maxTraceEntries)
	assert.Equal(t, at.Add(6*time.Hour), trace.Entries[0].At)
	assert.Equal(t, at.Add(time.Duration(maxTraceEntries+5)*time.Hour), trace.Entries[maxTraceEntries-1].At)
}

func traceServer(t *testing.T) (*Server, *mgmtstore.Store) {
	t.Helper()
	srv := newEpisodeServer(t, false)
	store, _, err := mgmtstore.Open(context.Background(), filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	srv.opts.History = store
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)
	return rebuilt, store
}

func TestEpisodeTraceEndpointReadsTheStoredHistory(t *testing.T) {
	ctx := context.Background()
	srv, store := traceServer(t)

	rec := serve(srv, editorRequest(http.MethodGet, "/api/v1/feeds/news.daily/episodes/old/trace", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"entries":[],"truncated":false}`, rec.Body.String())

	require.NoError(t, store.AppendExecutionEvent(ctx, mgmtstore.ExecutionEvent{ExecutionID: "run-1", FeedID: "news.daily", Event: "started"}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, mgmtstore.EpisodeDecision{ExecutionID: "run-1", FeedID: "news.daily", EpisodeID: "old", ReasonCode: "downloaded", Reason: "episode media downloaded successfully", Source: "automatic_detection"}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, mgmtstore.EpisodeDecision{ExecutionID: "run-1", FeedID: "news.daily", EpisodeID: "mid", ReasonCode: "downloaded", Source: "automatic_detection"}))
	require.NoError(t, store.AppendExecutionEvent(ctx, mgmtstore.ExecutionEvent{ExecutionID: "run-1", FeedID: "news.daily", Event: "succeeded"}))
	finished := time.Now().UTC()
	payload, err := json.Marshal(update.SignatureJob{ID: "job-1", Kind: update.SignatureJobReprocess, FeedID: "news.daily", EpisodeID: "old", State: update.SignatureJobDone, FinishedAt: &finished})
	require.NoError(t, err)
	require.NoError(t, store.SaveFinishedSignatureJob(ctx, mgmtstore.FinishedSignatureJob{ID: "job-1", FeedID: "news.daily", FinishedAt: finished, Payload: payload}))

	rec = serve(srv, editorRequest(http.MethodGet, "/api/v1/feeds/news.daily/episodes/old/trace", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	var trace EpisodeTrace
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &trace))
	got := traceSteps(trace)
	assert.Equal(t, []string{"run:started", "decision:downloaded", "run:succeeded", "job:done"}, got, "the other episode's decision is not in this trace")

	for path, want := range map[string]string{
		"/api/v1/feeds/nope/episodes/old/trace":        "Feed not found.",
		"/api/v1/feeds/news.daily/episodes/nope/trace": "Episode not found.",
	} {
		rec := serve(srv, editorRequest(http.MethodGet, path, "", false))
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
		assert.Contains(t, rec.Body.String(), want, path)
	}
}

func TestTraceAndRecoveryAreForAdministratorsOnly(t *testing.T) {
	srv, signIn := fullServer(t, &fakeRecoveryJobs{})
	for _, pattern := range []string{"GET /api/v1/feeds/{id}/episodes/{episode}/trace", "GET /api/v1/feeds/{id}/episodes/{episode}/recovery-preview", "POST /api/feeds/{id}/signature-jobs"} {
		require.Contains(t, srv.routes, pattern)
		listener := serve(srv, requestFor(pattern, signIn(authz.RoleListener)))
		assert.Equal(t, http.StatusForbidden, listener.Code, pattern)
		assert.Equal(t, apierror.KindForbidden, errorKind(t, listener), pattern)
	}
}

func traceSteps(trace EpisodeTrace) []string {
	steps := make([]string, 0, len(trace.Entries))
	for _, e := range trace.Entries {
		steps = append(steps, e.Kind+":"+e.Event)
	}
	return steps
}

func TestEpisodeTraceExposesRedactedDownloadAndHookEvidence(t *testing.T) {
	ctx := context.Background()
	srv, store := traceServer(t)
	const (
		execID   = "run-evidence-1"
		queryKey = "SYNTHETIC-QUERY-SECRET"
		bearer   = "SYNTHETIC-BEARER-SECRET"
		password = "SYNTHETIC-PASSWORD-SECRET"
		errorKey = "SYNTHETIC-ERROR-SECRET"
		hookKey  = "SYNTHETIC-HOOK-SECRET"
	)
	download := model.Evidence{
		Kind: "download", Outcome: "failed", Error: "GET https://api.example/v?key=" + errorKey + " failed",
		FailureCategory: model.FailureCategoryProvider, ReasonCode: model.ReasonDownloadFailed,
		Download: &model.DownloadEvidence{
			Downloader: model.DownloaderEvidence{Binary: "/opt/yt-dlp", Version: "2026.12.12", Dependencies: []string{"ffmpeg 6.1"}, TimeoutSeconds: 600},
			Args:       []string{"--format", "bestaudio", "--password", password, "--add-header", "Authorization: Bearer " + bearer, "https://video.example/v?key=" + queryKey},
			Settings: model.DownloadSettings{
				FeedID: "news.daily", Provider: "youtube", SourceURL: "https://youtube.com/channel/news?key=" + queryKey,
				MediaURL: "https://video.example/v?key=" + queryKey, Format: "audio", Quality: "high", MaxHeight: 720,
				YouTubeDLArgs: []string{"--embed-subs", "--api-key", errorKey}, Filters: model.FilterSnapshot{Title: "news", MaxAge: 7},
				PageSize: 10, PlaylistSort: "desc",
			},
		},
	}
	hook := model.Evidence{
		Kind: "hook", Outcome: "failed", Error: "hook exited 1: https://hook.example/notify?token=" + hookKey,
		FailureCategory: model.FailureCategoryHook, ReasonCode: model.ReasonHookFailed,
		Hook: &model.HookEvidence{List: "post_episode_download", Index: 0, Name: "notify", Mode: "direct", TimeoutSeconds: 30, Outcome: "failed",
			Error: "hook exited 1: https://hook.example/notify?token=" + hookKey, FailureCategory: model.FailureCategoryHook, ReasonCode: model.ReasonHookFailed},
	}
	payload, err := json.Marshal(download)
	require.NoError(t, err)
	hookPayload, err := json.Marshal(hook)
	require.NoError(t, err)
	require.NoError(t, store.AppendExecutionEvent(ctx, mgmtstore.ExecutionEvent{ExecutionID: execID, FeedID: "news.daily", Event: "started"}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, mgmtstore.EpisodeDecision{ExecutionID: execID, FeedID: "news.daily", EpisodeID: "old", ReasonCode: "downloading", Reason: "episode selected for download", Source: model.DecisionSourceAutomatic}))
	require.NoError(t, store.AppendExecutionEvidence(ctx, mgmtstore.ExecutionEvidence{ExecutionID: execID, FeedID: "news.daily", EpisodeID: "old", Kind: "download", Outcome: "failed", Payload: payload}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, mgmtstore.EpisodeDecision{ExecutionID: execID, FeedID: "news.daily", EpisodeID: "old", ReasonCode: model.ReasonHookFailed, Reason: "post_episode_download hook 1 failed: https://hook.example/notify?token=" + hookKey, Source: model.DecisionSourceError, FailureCategory: model.FailureCategoryHook}))
	require.NoError(t, store.AppendExecutionEvidence(ctx, mgmtstore.ExecutionEvidence{ExecutionID: execID, FeedID: "news.daily", EpisodeID: "old", Kind: "hook", Outcome: "failed", Payload: hookPayload}))
	require.NoError(t, store.AppendEpisodeDecision(ctx, mgmtstore.EpisodeDecision{ExecutionID: execID, FeedID: "news.daily", EpisodeID: "old", ReasonCode: model.ReasonDownloadFailed, Reason: "episode download failed", Source: model.DecisionSourceError}))
	require.NoError(t, store.AppendExecutionEvent(ctx, mgmtstore.ExecutionEvent{ExecutionID: execID, FeedID: "news.daily", Event: "failed"}))

	rec := serve(srv, editorRequest(http.MethodGet, "/api/v1/feeds/news.daily/episodes/old/trace", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	for _, secret := range []string{queryKey, bearer, password, errorKey, hookKey, "SYNTHETIC"} {
		assert.NotContains(t, body, secret)
	}
	var trace EpisodeTrace
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &trace))
	var downloads, hooks []TraceEntry
	for _, entry := range trace.Entries {
		switch entry.Kind {
		case TraceDownload:
			downloads = append(downloads, entry)
		case TraceHook:
			hooks = append(hooks, entry)
		}
	}
	require.Len(t, downloads, 1)
	require.NotNil(t, downloads[0].Evidence)
	require.NotNil(t, downloads[0].Evidence.Download)
	d := downloads[0].Evidence.Download
	assert.Equal(t, execID, downloads[0].ExecutionID, "evidence carries the run correlation ID")
	assert.Equal(t, "/opt/yt-dlp", d.Downloader.Binary)
	assert.Equal(t, "2026.12.12", d.Downloader.Version)
	assert.Equal(t, []string{"ffmpeg 6.1"}, d.Downloader.Dependencies)
	assert.Contains(t, d.Args, "--format")
	assert.Contains(t, d.Args, "--password")
	assert.Contains(t, d.Args, "***")
	assert.Equal(t, "https://video.example/v?…", d.Args[len(d.Args)-1])
	assert.Equal(t, "https://youtube.com/channel/news?…", d.Settings.SourceURL)
	assert.Equal(t, "audio", d.Settings.Format)
	assert.Equal(t, "high", d.Settings.Quality)
	assert.Equal(t, 720, d.Settings.MaxHeight)
	assert.Equal(t, "news", d.Settings.Filters.Title)
	assert.Contains(t, downloads[0].Evidence.Error, "https://api.example/v?…")
	assert.Equal(t, model.FailureCategoryProvider, downloads[0].FailureCategory)

	require.Len(t, hooks, 1)
	require.NotNil(t, hooks[0].Evidence)
	require.NotNil(t, hooks[0].Evidence.Hook)
	h := hooks[0].Evidence.Hook
	assert.Equal(t, execID, hooks[0].ExecutionID)
	assert.Equal(t, "post_episode_download", h.List)
	assert.Equal(t, 0, h.Index)
	assert.Equal(t, "notify", h.Name)
	assert.Equal(t, "direct", h.Mode)
	assert.Equal(t, 30, h.TimeoutSeconds)
	assert.Equal(t, "failed", h.Outcome)
	assert.Equal(t, model.FailureCategoryHook, h.FailureCategory)
	assert.Equal(t, model.ReasonHookFailed, h.ReasonCode)
	assert.Contains(t, hooks[0].Evidence.Error, "https://hook.example/notify?…")

	var hookDecision *TraceEntry
	for i := range trace.Entries {
		if trace.Entries[i].Kind == TraceDecision && trace.Entries[i].Event == model.ReasonHookFailed {
			hookDecision = &trace.Entries[i]
		}
	}
	require.NotNil(t, hookDecision, "a hook failure is recorded as a decision")
	assert.Equal(t, model.FailureCategoryHook, hookDecision.FailureCategory)
	assert.Equal(t, execID, hookDecision.ExecutionID)
	assert.NotContains(t, hookDecision.Reason, hookKey)
}
