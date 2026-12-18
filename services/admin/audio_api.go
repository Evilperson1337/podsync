package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

// AudioPreviews serves audio for manually confirming detections: a section of an episode and a
// signature clip. The update manager implements it alongside SignatureJobs, and the routes exist
// only when it does.
type AudioPreviews interface {
	EpisodeSnippet(ctx context.Context, feedID, episodeID string, start, duration time.Duration) ([]byte, error)
	SignatureClipPath(feedID, name string) (string, error)
	// EpisodeMediaPath locates an episode's stored media for whole-episode playback.
	EpisodeMediaPath(ctx context.Context, feedID, episodeID string) (string, error)
	// CreateClip saves a stretch of an episode as a signature clip.
	CreateClip(ctx context.Context, feedID string, req update.ClipRequest) (update.CreatedClip, error)
}

func (s *Server) registerAudioRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/feeds/{id}/episodes/{episode}/audio", s.handleEpisodeAudio)
	mux.HandleFunc("GET /api/feeds/{id}/signatures/{name}/audio", s.handleClipAudio)
	mux.HandleFunc("GET /api/feeds/{id}/episodes/{episode}/media", s.handleEpisodeMedia)
	mux.HandleFunc("POST /api/feeds/{id}/clips", s.handleCreateClip)
}

func (s *Server) handleCreateClip(w http.ResponseWriter, r *http.Request) {
	var req update.ClipRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, errors.Wrap(err, "invalid request"), nil, nil)
		return
	}
	feedID := r.PathValue("id")
	clip, err := s.audio.CreateClip(r.Context(), feedID, req)
	if err != nil {
		var request *update.AudioRequestError
		if errors.As(err, &request) {
			apierror.Write(w, r, apierror.Invalid(request.Message, map[string]string{"episode_id": request.Message}))
			return
		}
		status := audioErrorStatus(err)
		if errors.Is(err, update.ErrClipExists) {
			status = http.StatusConflict
		}
		writeError(w, status, err, nil, nil)
		return
	}
	log.WithFields(log.Fields{"feed_id": feedID, "episode_id": req.EpisodeID, "clip": clip.Name, "start": clip.Start, "end": clip.End, "user": UserFromContext(r.Context())}).Info("signature clip created from an episode via the admin interface")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(clip)
}

func parseSeconds(raw string) (time.Duration, bool) {
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value < 0 || value > 1e6 {
		return 0, false
	}
	return time.Duration(value * float64(time.Second)), true
}

func (s *Server) handleEpisodeAudio(w http.ResponseWriter, r *http.Request) {
	start, okStart := parseSeconds(r.URL.Query().Get("start"))
	duration, okDuration := parseSeconds(r.URL.Query().Get("duration"))
	if !okStart || !okDuration || duration <= 0 {
		writeError(w, http.StatusBadRequest, errors.New("start and duration (in seconds) are required"), nil, nil)
		return
	}
	data, err := s.audio.EpisodeSnippet(r.Context(), r.PathValue("id"), r.PathValue("episode"), start, duration)
	if err != nil {
		writeError(w, audioErrorStatus(err), err, nil, nil)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, "preview.wav", time.Time{}, bytes.NewReader(data))
}

// handleEpisodeMedia serves the stored episode file with range support, so the browser can play and
// seek through the whole episode.
func (s *Server) handleEpisodeMedia(w http.ResponseWriter, r *http.Request) {
	path, err := s.audio.EpisodeMediaPath(r.Context(), r.PathValue("id"), r.PathValue("episode"))
	if err != nil {
		writeError(w, audioErrorStatus(err), err, nil, nil)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeFile(w, r, path)
}

func (s *Server) handleClipAudio(w http.ResponseWriter, r *http.Request) {
	path, err := s.audio.SignatureClipPath(r.PathValue("id"), r.PathValue("name"))
	if err != nil {
		writeError(w, audioErrorStatus(err), err, nil, nil)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, path)
}

func audioErrorStatus(err error) int {
	var request *update.AudioRequestError
	switch {
	case errors.Is(err, model.ErrNotFound):
		return http.StatusNotFound
	case errors.As(err, &request):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
