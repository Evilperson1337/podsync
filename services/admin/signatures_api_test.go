package admin

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

type fakeSignatureJobs struct {
	started  []update.SignatureJobRequest
	startErr error
	jobs     map[string]update.SignatureJob
	canceled []string
}

func (f *fakeSignatureJobs) StartSignatureJob(req update.SignatureJobRequest) (update.SignatureJob, error) {
	if f.startErr != nil {
		return update.SignatureJob{}, f.startErr
	}
	f.started = append(f.started, req)
	return update.SignatureJob{ID: "job1", Kind: req.Kind, FeedID: req.FeedID, State: update.SignatureJobQueued}, nil
}

func (f *fakeSignatureJobs) SignatureJob(id string) (update.SignatureJob, bool) {
	job, ok := f.jobs[id]
	return job, ok
}

func (f *fakeSignatureJobs) SignatureJobs(feedID string) []update.SignatureJob {
	out := []update.SignatureJob{}
	for _, job := range f.jobs {
		if job.FeedID == feedID {
			out = append(out, job)
		}
	}
	return out
}

func (f *fakeSignatureJobs) CancelSignatureJob(id string) bool {
	if _, ok := f.jobs[id]; !ok {
		return false
	}
	f.canceled = append(f.canceled, id)
	return true
}

func newSignatureServer(t *testing.T, jobs *fakeSignatureJobs) (*Server, *fakeFiles) {
	t.Helper()
	cfg := proxyConfig()
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	srv, database := newTestServer(t, cfg, fakeRuntime{feeds: []FeedRuntime{{Config: &feed.Config{ID: "show", URL: "https://example.com/show"}}}})
	files := &fakeFiles{}
	srv.opts.Files = files
	srv.opts.Signatures = jobs
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, database.AddFeed(t.Context(), "show", &model.Feed{ID: "show", Episodes: []*model.Episode{
		{ID: "old", Title: "Old", Status: model.EpisodePublished, PubDate: now.Add(-time.Hour), AccessLevel: model.AccessPremium},
		{ID: "new", Title: "New", Status: model.EpisodeNew, PubDate: now},
	}}))
	return rebuilt, files
}

func TestEpisodesEndpoint(t *testing.T) {
	srv, _ := newSignatureServer(t, &fakeSignatureJobs{})

	rec := serve(srv, editorRequest(http.MethodGet, "/api/feeds/show/episodes", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct{ Episodes []EpisodeSummary }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Episodes, 2)
	assert.Equal(t, "new", body.Episodes[0].ID, "newest first")
	assert.False(t, body.Episodes[0].Downloaded)
	assert.True(t, body.Episodes[1].Downloaded)
	assert.Equal(t, "premium", body.Episodes[1].AccessLevel)

	rec = serve(srv, editorRequest(http.MethodGet, "/api/feeds/nope/episodes", "", false))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestStartSignatureJobEndpoint(t *testing.T) {
	jobs := &fakeSignatureJobs{}
	srv, _ := newSignatureServer(t, jobs)

	body := `{"kind":"check","episode_id":"old","feed_id":"ignored","rule":{"file":"clip.wav","action":"remove_segment","pre":1.5}}`
	rec := serve(srv, editorRequest(http.MethodPost, "/api/feeds/show/signature-jobs", body, true))
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	require.Len(t, jobs.started, 1)
	assert.Equal(t, "show", jobs.started[0].FeedID, "the feed comes from the path, not the body")
	assert.Equal(t, "old", jobs.started[0].EpisodeID)
	assert.Equal(t, feed.Number(1.5), jobs.started[0].Rule.PreSeconds)

	rec = serve(srv, editorRequest(http.MethodPost, "/api/feeds/show/signature-jobs", body, false))
	assert.Equal(t, http.StatusForbidden, rec.Code, "state-changing requests need the admin header")

	for _, tt := range []struct {
		err  error
		want int
	}{
		{errors.Wrap(model.ErrNotFound, "episode"), http.StatusNotFound},
		{update.ErrSignatureJobsBusy, http.StatusTooManyRequests},
		{errors.New("invalid rule"), http.StatusUnprocessableEntity},
	} {
		jobs.startErr = tt.err
		rec = serve(srv, editorRequest(http.MethodPost, "/api/feeds/show/signature-jobs", body, true))
		assert.Equal(t, tt.want, rec.Code, tt.err.Error())
	}
}

func TestSignatureJobEndpoints(t *testing.T) {
	jobs := &fakeSignatureJobs{jobs: map[string]update.SignatureJob{"job1": {ID: "job1", FeedID: "show", State: update.SignatureJobRunning}}}
	srv, _ := newSignatureServer(t, jobs)

	rec := serve(srv, editorRequest(http.MethodGet, "/api/signature-jobs/job1", "", false))
	require.Equal(t, http.StatusOK, rec.Code)
	var job update.SignatureJob
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &job))
	assert.Equal(t, update.SignatureJobRunning, job.State)

	rec = serve(srv, editorRequest(http.MethodGet, "/api/signature-jobs/nope", "", false))
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = serve(srv, editorRequest(http.MethodGet, "/api/feeds/show/signature-jobs", "", false))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"job1"`)

	rec = serve(srv, editorRequest(http.MethodPost, "/api/signature-jobs/job1/cancel", "", true))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"job1"}, jobs.canceled)
	rec = serve(srv, editorRequest(http.MethodPost, "/api/signature-jobs/nope/cancel", "", true))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestMeReportsSignatures(t *testing.T) {
	srv, _ := newSignatureServer(t, &fakeSignatureJobs{})
	rec := serve(srv, editorRequest(http.MethodGet, "/api/me", "", false))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"signatures":true`)
}
