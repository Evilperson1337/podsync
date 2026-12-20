package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

type fakeAudio struct {
	fakeSignatureJobs
	clip      string
	start     time.Duration
	duration  time.Duration
	renderErr error
	created   update.ClipRequest
	createErr error
}

func (f *fakeAudio) EpisodeSnippet(_ context.Context, _, _ string, start, duration time.Duration) ([]byte, error) {
	f.start, f.duration = start, duration
	if f.renderErr != nil {
		return nil, f.renderErr
	}
	return []byte("RIFFfakeWAVEdata"), nil
}

func (f *fakeAudio) EpisodeMediaPath(_ context.Context, _, episodeID string) (string, error) {
	if episodeID == "old" {
		return f.clip, nil
	}
	return "", errors.Wrap(model.ErrNotFound, "media")
}

func (f *fakeAudio) CreateClip(_ context.Context, _ string, req update.ClipRequest) (update.CreatedClip, error) {
	f.created = req
	if f.createErr != nil {
		return update.CreatedClip{}, f.createErr
	}
	return update.CreatedClip{Name: req.Name + ".wav", Size: 1234, Start: req.Start, End: req.End}, nil
}

func (f *fakeAudio) SignatureClipPath(_, name string) (string, error) {
	if name == "clip.wav" {
		return f.clip, nil
	}
	if name == "bad" {
		return "", &update.AudioRequestError{Message: "invalid clip name"}
	}
	return "", errors.Wrap(model.ErrNotFound, "clip")
}

func TestAudioEndpoints(t *testing.T) {
	srv, _ := newSignatureServer(t, &fakeSignatureJobs{})
	get := func(s *Server, path string) int {
		return serve(s, editorRequest(http.MethodGet, path, "", false)).Code
	}
	assert.Equal(t, http.StatusNotFound, get(srv, "/api/feeds/show/episodes/old/audio?start=1&duration=2"), "no audio backend, no route")

	clip := filepath.Join(t.TempDir(), "clip.wav")
	require.NoError(t, os.WriteFile(clip, []byte("clip-bytes"), 0o600))
	audio := &fakeAudio{clip: clip}
	srv.opts.Signatures = audio
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)

	rec := serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/episodes/old/audio?start=12.5&duration=20", "", false))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "audio/wav", rec.Header().Get("Content-Type"))
	assert.Equal(t, "bytes", rec.Header().Get("Accept-Ranges"), "ranges let the browser seek")
	assert.Equal(t, 12500*time.Millisecond, audio.start)
	assert.Equal(t, 20*time.Second, audio.duration)

	for _, query := range []string{"", "?start=1", "?start=-1&duration=2", "?start=x&duration=2", "?start=1&duration=0"} {
		assert.Equal(t, http.StatusBadRequest, get(rebuilt, "/api/feeds/show/episodes/old/audio"+query), query)
	}
	audio.renderErr = errors.Wrap(model.ErrNotFound, "no media")
	assert.Equal(t, http.StatusNotFound, get(rebuilt, "/api/feeds/show/episodes/old/audio?start=1&duration=2"))
	audio.renderErr = &update.AudioRequestError{Message: "bad"}
	assert.Equal(t, http.StatusBadRequest, get(rebuilt, "/api/feeds/show/episodes/old/audio?start=1&duration=2"))
	audio.renderErr = errors.New("ffmpeg exploded")
	assert.Equal(t, http.StatusInternalServerError, get(rebuilt, "/api/feeds/show/episodes/old/audio?start=1&duration=2"))

	rec = serve(rebuilt, editorRequest(http.MethodGet, "/api/feeds/show/signatures/clip.wav/audio", "", false))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "clip-bytes", rec.Body.String())
	assert.Equal(t, http.StatusNotFound, get(rebuilt, "/api/feeds/show/signatures/other.wav/audio"))

	media := editorRequest(http.MethodGet, "/api/feeds/show/episodes/old/media", "", false)
	media.Header.Set("Range", "bytes=0-3")
	rec = serve(rebuilt, media)
	require.Equal(t, http.StatusPartialContent, rec.Code, "the whole episode is served with ranges so the browser can seek")
	assert.Equal(t, "clip", rec.Body.String())
	assert.Equal(t, http.StatusNotFound, get(rebuilt, "/api/feeds/show/episodes/new/media"))
	assert.Equal(t, http.StatusBadRequest, get(rebuilt, "/api/feeds/show/signatures/bad/audio"))
}

func TestCreateClipEndpoint(t *testing.T) {
	srv, _ := newSignatureServer(t, &fakeSignatureJobs{})
	audio := &fakeAudio{}
	srv.opts.Signatures = audio
	rebuilt, err := New(srv.opts)
	require.NoError(t, err)
	post := func(body string, csrf bool) *httptest.ResponseRecorder {
		return serve(rebuilt, editorRequest(http.MethodPost, "/api/feeds/show/clips", body, csrf))
	}

	rec := post(`{"episode_id":"old","start":12.25,"end":20.5,"name":"intro","replace":true}`, true)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var clip update.CreatedClip
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &clip))
	assert.Equal(t, "intro.wav", clip.Name)
	assert.Equal(t, update.ClipRequest{EpisodeID: "old", Start: 12.25, End: 20.5, Name: "intro", Replace: true}, audio.created)

	assert.Equal(t, http.StatusForbidden, post(`{}`, false).Code, "state-changing calls need the CSRF header")
	assert.Equal(t, http.StatusBadRequest, post(`not json`, true).Code)
	for err, want := range map[error]int{
		errors.Wrap(update.ErrClipExists, "name"): http.StatusConflict,
		&update.AudioRequestError{Message: "bad"}: http.StatusUnprocessableEntity,
		errors.Wrap(model.ErrNotFound, "episode"): http.StatusNotFound,
		errors.New("ffmpeg exploded"):             http.StatusInternalServerError,
	} {
		audio.createErr = err
		assert.Equal(t, want, post(`{"episode_id":"old","start":1,"end":3,"name":"x"}`, true).Code, err.Error())
	}
}
