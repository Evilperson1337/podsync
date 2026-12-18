package admin

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/internal/logbuf"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

func newLogsServer(t *testing.T) (*Server, *logbuf.Buffer) {
	t.Helper()
	cfg := proxyConfig()
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	srv, database := newTestServer(t, cfg, fakeRuntime{feeds: []FeedRuntime{
		{Config: &feed.Config{ID: "show", URL: "https://www.youtube.com/channel/UC1", Format: model.FormatAudio}},
		{Config: &feed.Config{ID: "other", URL: "https://www.youtube.com/channel/UC2", Format: model.FormatAudio}},
	}})
	logs := logbuf.New(0)
	srv.opts.Logs = logs
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)

	now := time.Now().UTC()
	require.NoError(t, database.AddFeed(t.Context(), "show", &model.Feed{ID: "show", Episodes: []*model.Episode{
		{ID: "cut", Title: "Trimmed episode", Status: model.EpisodeStored, PubDate: now, Trim: &model.TrimRecord{
			At: now.Add(-time.Minute), OriginalSeconds: 100, FinalSeconds: 90, Applied: true,
			Sources:  []model.TrimSource{{Source: "sponsorblock", State: "ok", Found: 1, Selected: []string{"intro", "outro"}}},
			Segments: []model.TrimSegment{{Source: "sponsorblock", Category: "intro", Start: 0, End: 10, Removed: true}},
		}},
		{ID: "plain", Title: "Nothing found", Status: model.EpisodeStored, PubDate: now, Trim: &model.TrimRecord{
			At: now.Add(-time.Hour), OriginalSeconds: 60, FinalSeconds: 60,
			Sources: []model.TrimSource{{Source: "signature", State: "ok", Message: "intro.wav", Found: 0}},
		}},
		{ID: "never", Title: "Never processed", Status: model.EpisodeStored, PubDate: now},
	}}))
	require.NoError(t, database.AddFeed(t.Context(), "other", &model.Feed{ID: "other", Episodes: []*model.Episode{
		{ID: "broken", Title: "Lookup failed", Status: model.EpisodeStored, PubDate: now, Trim: &model.TrimRecord{
			At: now, OriginalSeconds: 30, FinalSeconds: 30,
			Sources: []model.TrimSource{{Source: "sponsorblock", State: "unavailable", Message: "SponsorBlock could not be reached: timeout"}},
		}},
	}}))
	return rebuilt, logs
}

func get(t *testing.T, srv *Server, path string) int {
	t.Helper()
	return serve(srv, editorRequest(http.MethodGet, path, "", false)).Code
}

func TestLogsEndpoint(t *testing.T) {
	srv, logs := newLogsServer(t)
	logs.Add(time.Now(), "info", "Signature match found", map[string]interface{}{"feed_id": "show"})
	logs.Add(time.Now(), "warning", "SponsorBlock request failed", map[string]interface{}{"feed_id": "other", "error": "timeout"})
	logs.Add(time.Now(), "debug", "decoding", map[string]interface{}{"feed_id": "show"})

	read := func(query string) logbuf.Result {
		rec := serve(srv, editorRequest(http.MethodGet, "/api/logs"+query, "", false))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var result logbuf.Result
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		return result
	}
	assert.Len(t, read("").Entries, 3)
	assert.Len(t, read("?level=warning").Entries, 1)
	assert.Len(t, read("?feed=show").Entries, 2)
	assert.Len(t, read("?q="+url.QueryEscape("TIMEOUT")).Entries, 1)
	newest := read("").Newest
	assert.Empty(t, read("?since="+jsonNumber(newest)).Entries)
	assert.Len(t, read("?limit=1").Entries, 1)

	rec := serve(srv, editorRequest(http.MethodGet, "/api/logs/download?feed=other", "", false))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "podsync.log")
	assert.Contains(t, rec.Body.String(), "WARNING SponsorBlock request failed")
	assert.Contains(t, rec.Body.String(), `error="timeout"`)
	assert.NotContains(t, rec.Body.String(), "Signature match found")
}

func TestLogsEndpointsRedactSecrets(t *testing.T) {
	srv, logs := newLogsServer(t)
	logs.Add(time.Now(), "error", `updating "https://api.example/feed?key=SYNTHETIC-MSG-KEY"`, map[string]interface{}{
		"feed_id":    "show",
		"source_url": "https://youtube.example/channel?key=SYNTHETIC-SOURCE-KEY",
		"media_url":  "https://cdn.example/v?token=SYNTHETIC-MEDIA-KEY",
		"error":      `Get "https://api.example/v?key=SYNTHETIC-ERROR-KEY": 403`,
	})

	rec := serve(srv, editorRequest(http.MethodGet, "/api/logs", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, secret := range []string{"SYNTHETIC-MSG-KEY", "SYNTHETIC-SOURCE-KEY", "SYNTHETIC-MEDIA-KEY", "SYNTHETIC-ERROR-KEY"} {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	assert.Contains(t, rec.Body.String(), "https://api.example/feed?…")

	rec = serve(srv, editorRequest(http.MethodGet, "/api/logs/download", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, secret := range []string{"SYNTHETIC-MSG-KEY", "SYNTHETIC-SOURCE-KEY", "SYNTHETIC-MEDIA-KEY", "SYNTHETIC-ERROR-KEY"} {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	assert.Contains(t, rec.Body.String(), "https://cdn.example/v?…")
}

func jsonNumber(n uint64) string {
	data, _ := json.Marshal(n)
	return string(data)
}

func TestLogRoutesNeedABuffer(t *testing.T) {
	srv, _ := newLogsServer(t)
	srv.opts.Logs = nil
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, get(t, rebuilt, "/api/logs"))
	assert.Equal(t, http.StatusNotFound, get(t, rebuilt, "/api/reports"))
}

func TestReportsEndpoint(t *testing.T) {
	srv, _ := newLogsServer(t)
	read := func(query string) (reports []ProcessingReport, total int) {
		rec := serve(srv, editorRequest(http.MethodGet, "/api/reports"+query, "", false))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body struct {
			Reports []ProcessingReport `json:"reports"`
			Total   int                `json:"total"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return body.Reports, body.Total
	}

	reports, total := read("")
	require.Len(t, reports, 3, "an episode that was never processed has no report")
	assert.Equal(t, 3, total)
	assert.Equal(t, []string{"broken", "cut", "plain"}, []string{reports[0].EpisodeID, reports[1].EpisodeID, reports[2].EpisodeID}, "newest first")

	byID := map[string]ProcessingReport{}
	for _, r := range reports {
		byID[r.EpisodeID] = r
	}
	assert.Equal(t, "cut", byID["cut"].Outcome)
	assert.Equal(t, "none", byID["plain"].Outcome)
	assert.Equal(t, "problem", byID["broken"].Outcome)
	assert.Equal(t, "cut.mp3", byID["cut"].File)
	texts := make([]string, 0, len(byID["cut"].Lines))
	for _, line := range byID["cut"].Lines {
		texts = append(texts, line.Text)
	}
	assert.Contains(t, texts, "intro found at 0:00–0:10, trimming")
	assert.Contains(t, texts, "outro not found")
	assert.Contains(t, texts, "Cut 0:10 from 'cut.mp3' (1:40 → 1:30)")

	only, _ := read("?outcome=cut")
	require.Len(t, only, 1)
	assert.Equal(t, "cut", only[0].EpisodeID)
	inFeed, _ := read("?feed=other")
	require.Len(t, inFeed, 1)
	assert.Equal(t, "broken", inFeed[0].EpisodeID)
	found, _ := read("?q=" + url.QueryEscape("OUTRO NOT FOUND"))
	require.Len(t, found, 1, "text search covers the report lines")
	assert.Equal(t, "cut", found[0].EpisodeID)
	limited, total := read("?limit=1")
	assert.Len(t, limited, 1)
	assert.Equal(t, 3, total)
}
