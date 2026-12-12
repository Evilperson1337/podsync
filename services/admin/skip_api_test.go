package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

type fakeSkipJobs struct {
	fakeSignatureJobs
}

func (f *fakeSkipJobs) SkipPreview(_ context.Context, feedID, episodeID string) (update.SkipPreview, error) {
	if episodeID == "missing" {
		return update.SkipPreview{}, errors.Wrap(model.ErrNotFound, "episode")
	}
	return update.SkipPreview{FeedID: feedID, ID: episodeID, Duration: 60, Segments: []update.SkipSegment{{Source: "sponsorblock", Category: "sponsor", Start: 5, End: 15, Action: update.SkipActionRemove}}}, nil
}

func (f *fakeSkipJobs) EpisodeWaveformRange(_ context.Context, _, episodeID string, start, duration time.Duration, points int) (update.Waveform, error) {
	if episodeID == "missing" {
		return update.Waveform{}, errors.Wrap(model.ErrNotFound, "media")
	}
	if duration > time.Hour {
		return update.Waveform{}, &update.AudioRequestError{Message: "too long"}
	}
	return update.Waveform{Start: start.Seconds(), Duration: duration.Seconds(), Peaks: []float64{float64(points)}}, nil
}

func (f *fakeSkipJobs) EpisodeWaveform(_ context.Context, _, episodeID string) (update.Waveform, error) {
	if episodeID == "missing" {
		return update.Waveform{}, errors.Wrap(model.ErrNotFound, "media")
	}
	return update.Waveform{Duration: 60, Peaks: []float64{0.1, 0.9}}, nil
}

func TestSkipEndpoints(t *testing.T) {
	srv, _ := newSignatureServer(t, &fakeSignatureJobs{})
	// A signature backend without skip previews has no skip routes.
	assert.Equal(t, http.StatusNotFound, serve(srv, editorRequest(http.MethodGet, "/api/feeds/show/episodes/old/skip", "", false)).Code)

	srv.opts.Signatures = &fakeSkipJobs{}
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)

	rec := serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/episodes/old/skip", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var preview update.SkipPreview
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &preview))
	assert.Equal(t, "old", preview.ID)
	require.Len(t, preview.Segments, 1)

	rec = serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/episodes/old/waveform", "", false))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"start":0,"duration":60,"peaks":[0.1,0.9]}`, rec.Body.String())

	rec = serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/episodes/old/waveform?start=10&duration=5&points=400", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"start":10,"duration":5,"peaks":[400]}`, rec.Body.String(), "a range request zooms in")
	assert.Equal(t, http.StatusBadRequest, serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/episodes/old/waveform?start=10", "", false)).Code)
	assert.Equal(t, http.StatusBadRequest, serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/episodes/old/waveform?start=0&duration=999999", "", false)).Code, "a refused range is a bad request")

	assert.Equal(t, http.StatusNotFound, serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/episodes/missing/skip", "", false)).Code)
	assert.Equal(t, http.StatusNotFound, serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/episodes/missing/waveform", "", false)).Code)
}

type fakeLearner struct {
	fakeSignatureJobs
	err error
}

func (f *fakeLearner) LearnClip(_ context.Context, feedID string, req update.LearnClipRequest) (update.LearnedClip, error) {
	if f.err != nil {
		return update.LearnedClip{}, f.err
	}
	return update.LearnedClip{Kind: req.Kind, File: "learned-intro.wav", Support: 2, Compared: 4, Rule: update.SignatureRule{File: "learned-intro.wav", Action: "cut_before"}}, nil
}

func TestLearnClipEndpoint(t *testing.T) {
	srv, _ := newSignatureServer(t, &fakeSignatureJobs{})
	req := func(s *Server) int {
		return serve(s, editorRequest(http.MethodPost, "/api/feeds/show/learn-clip", `{"kind":"intro"}`, true)).Code
	}
	assert.Equal(t, http.StatusMethodNotAllowed, req(srv), "no learner, no route")

	learner := &fakeLearner{}
	srv.opts.Signatures = learner
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)
	rec := serve(rebuilt, editorRequest(http.MethodPost, "/api/feeds/show/learn-clip", `{"kind":"intro"}`, true))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var clip update.LearnedClip
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &clip))
	assert.Equal(t, "learned-intro.wav", clip.File)

	assert.Equal(t, http.StatusForbidden, serve(rebuilt, editorRequest(http.MethodPost, "/api/feeds/show/learn-clip", `{"kind":"intro"}`, false)).Code, "state-changing calls need the CSRF header")

	for err, want := range map[error]int{
		update.ErrNoRepeatFound:                 http.StatusUnprocessableEntity,
		&update.LearnInputError{Message: "few"}: http.StatusUnprocessableEntity,
		errors.Wrap(model.ErrNotFound, "feed"):  http.StatusNotFound,
		errors.New("ffmpeg exploded"):           http.StatusInternalServerError,
	} {
		learner.err = err
		assert.Equal(t, want, req(rebuilt), err.Error())
	}
}
