package admin

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

// SkipPreviews reports an episode's skip segments and loudness outline. The update manager
// implements it alongside SignatureJobs, and the routes exist only when it does.
type SkipPreviews interface {
	SkipPreview(ctx context.Context, feedID, episodeID string) (update.SkipPreview, error)
	EpisodeWaveform(ctx context.Context, feedID, episodeID string) (update.Waveform, error)
	// EpisodeWaveformRange outlines one stretch of the episode in more detail, for zooming.
	EpisodeWaveformRange(ctx context.Context, feedID, episodeID string, start, duration time.Duration, points int) (update.Waveform, error)
}

func (s *Server) registerSkipRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/feeds/{id}/episodes/{episode}/skip", s.handleSkipPreview)
	mux.HandleFunc("GET /api/feeds/{id}/episodes/{episode}/waveform", s.handleWaveform)
}

func (s *Server) handleSkipPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := s.skip.SkipPreview(r.Context(), r.PathValue("id"), r.PathValue("episode"))
	if err != nil {
		writeError(w, skipErrorStatus(err), err, nil, nil)
		return
	}
	writeJSON(w, preview)
}

func (s *Server) handleWaveform(w http.ResponseWriter, r *http.Request) {
	var (
		waveform update.Waveform
		err      error
	)
	query := r.URL.Query()
	if query.Get("start") != "" || query.Get("duration") != "" {
		start, okStart := parseSeconds(query.Get("start"))
		duration, okDuration := parseSeconds(query.Get("duration"))
		if !okStart || !okDuration || duration <= 0 {
			writeError(w, http.StatusBadRequest, errors.New("start and duration (in seconds) must both be valid"), nil, nil)
			return
		}
		points, _ := strconv.Atoi(query.Get("points"))
		waveform, err = s.skip.EpisodeWaveformRange(r.Context(), r.PathValue("id"), r.PathValue("episode"), start, duration, points)
	} else {
		waveform, err = s.skip.EpisodeWaveform(r.Context(), r.PathValue("id"), r.PathValue("episode"))
	}
	if err != nil {
		writeError(w, skipErrorStatus(err), err, nil, nil)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	writeJSON(w, waveform)
}

func skipErrorStatus(err error) int {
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
