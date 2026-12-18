package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

// fakeRecoveryJobs previews a recovery for the episode "broken" and refuses every other one.
type fakeRecoveryJobs struct{ fakeSignatureJobs }

func (f *fakeRecoveryJobs) PreviewRecovery(_ context.Context, feedID, episodeID string) (update.RecoveryPreview, error) {
	switch episodeID {
	case "broken":
		return update.RecoveryPreview{
			FeedID: feedID, EpisodeID: episodeID, Title: "Broken",
			Current:   update.EpisodeState{Status: "error", ReasonCode: "download_failed", Reason: "GET https://api.example.com/v?key=SECRET-REASON failed", LastError: "GET https://api.example.com/v?id=1&key=SECRET-KEY failed: 403", RetryCount: 2},
			Recovered: update.EpisodeState{Status: "published", ReasonCode: "downloaded", RetryCount: 2},
			Artifacts: []update.RecoveryArtifact{{Kind: update.RecoveryArtifactMedia, Path: feedID + "/broken.mp3", Change: update.RecoveryWrite}},
			Token:     "recovery-1",
		}, nil
	case "cleaned":
		return update.RecoveryPreview{
			FeedID: feedID, EpisodeID: episodeID, Title: "Weekly roundup",
			Current:   update.EpisodeState{Status: "cleaned"},
			Recovered: update.EpisodeState{Status: "published", ReasonCode: "downloaded"},
			Artifacts: []update.RecoveryArtifact{{Kind: update.RecoveryArtifactMedia, Path: feedID + "/cleaned.mp3", Change: update.RecoveryWrite}},
			Warning:   "Recovery downloads this cleaned episode again from its source with the feed's current settings.",
			Token:     "recovery-cleaned",
		}, nil
	case "no-url":
		return update.RecoveryPreview{}, &update.AudioRequestError{Message: "this episode has no media address to download from"}
	case "missing":
		return update.RecoveryPreview{}, model.ErrNotFound
	default:
		return update.RecoveryPreview{}, &update.AudioRequestError{Message: "this episode is downloaded; reprocess it to replace its media"}
	}
}

func TestRecoveryPreviewEndpointAndStaleToken(t *testing.T) {
	srv, _ := newSignatureServer(t, &fakeSignatureJobs{})
	jobs := &fakeRecoveryJobs{}
	srv.opts.Signatures = jobs
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)

	rec := serve(rebuilt, editorRequest(http.MethodGet, "/api/v1/feeds/show/episodes/broken/recovery-preview", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.NotContains(t, rec.Body.String(), "SECRET-KEY", "the error text loses its URL query")
	assert.NotContains(t, rec.Body.String(), "SECRET-REASON", "the decision reason also loses its URL query")
	var preview update.RecoveryPreview
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &preview))
	assert.Equal(t, "recovery-1", preview.Token)
	assert.Equal(t, "error", preview.Current.Status)
	assert.Equal(t, "published", preview.Recovered.Status)
	assert.Equal(t, "show/broken.mp3", preview.Artifacts[0].Path)

	refused := serve(rebuilt, editorRequest(http.MethodGet, "/api/v1/feeds/show/episodes/old/recovery-preview", "", false))
	assert.Equal(t, http.StatusUnprocessableEntity, refused.Code)
	assert.Contains(t, refused.Body.String(), "reprocess it")
	missing := serve(rebuilt, editorRequest(http.MethodGet, "/api/v1/feeds/show/episodes/missing/recovery-preview", "", false))
	assert.Equal(t, http.StatusNotFound, missing.Code)

	request := `{"kind":"recover","episode_id":"broken","preview_token":"recovery-1"}`
	started := serve(rebuilt, editorRequest(http.MethodPost, "/api/feeds/show/signature-jobs", request, true))
	require.Equal(t, http.StatusAccepted, started.Code, started.Body.String())
	require.Len(t, jobs.started, 1)
	assert.Equal(t, update.SignatureJobRecover, jobs.started[0].Kind)
	assert.Equal(t, "recovery-1", jobs.started[0].PreviewToken)
	assert.Contains(t, started.Body.String(), `"operation_id"`)

	jobs.startErr = update.ErrRecoveryPreviewStale
	conflict := serve(rebuilt, editorRequest(http.MethodPost, "/api/feeds/show/signature-jobs", request, true))
	assert.Equal(t, http.StatusConflict, conflict.Code)
	assert.Contains(t, conflict.Body.String(), "Review it again")

	jobs.startErr = nil
	cleanedPreview := serve(rebuilt, editorRequest(http.MethodGet, "/api/v1/feeds/show/episodes/cleaned/recovery-preview", "", false))
	require.Equal(t, http.StatusOK, cleanedPreview.Code, cleanedPreview.Body.String())
	var cleaned update.RecoveryPreview
	require.NoError(t, json.Unmarshal(cleanedPreview.Body.Bytes(), &cleaned))
	assert.Equal(t, "cleaned", cleaned.Current.Status)
	assert.Equal(t, "published", cleaned.Recovered.Status)
	assert.Contains(t, cleaned.Warning, "cleaned episode")
	assert.Equal(t, "recovery-cleaned", cleaned.Token)
	cleanedStart := serve(rebuilt, editorRequest(http.MethodPost, "/api/feeds/show/signature-jobs", `{"kind":"recover","episode_id":"cleaned","preview_token":"recovery-cleaned"}`, true))
	require.Equal(t, http.StatusAccepted, cleanedStart.Code, cleanedStart.Body.String())
	require.Len(t, jobs.started, 2)
	assert.Equal(t, "cleaned", jobs.started[1].EpisodeID)
	assert.Equal(t, "recovery-cleaned", jobs.started[1].PreviewToken)

	noURL := serve(rebuilt, editorRequest(http.MethodGet, "/api/v1/feeds/show/episodes/no-url/recovery-preview", "", false))
	assert.Equal(t, http.StatusUnprocessableEntity, noURL.Code)
	assert.Contains(t, noURL.Body.String(), "no media address")
}
