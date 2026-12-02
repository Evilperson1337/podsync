package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

// ClipLearner finds audio that repeats across a feed's episodes. The update manager implements it
// alongside SignatureJobs, and the route exists only when it does.
type ClipLearner interface {
	LearnClip(ctx context.Context, feedID string, req update.LearnClipRequest) (update.LearnedClip, error)
}

func (s *Server) registerLearnRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/feeds/{id}/learn-clip", s.handleLearnClip)
}

func (s *Server) handleLearnClip(w http.ResponseWriter, r *http.Request) {
	var req update.LearnClipRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, errors.Wrap(err, "invalid request"), nil, nil)
		return
	}
	feedID := r.PathValue("id")
	clip, err := s.learner.LearnClip(r.Context(), feedID, req)
	if err != nil {
		var input *update.LearnInputError
		switch {
		case errors.Is(err, model.ErrNotFound):
			writeError(w, http.StatusNotFound, err, nil, nil)
		case errors.As(err, &input), errors.Is(err, update.ErrNoRepeatFound):
			writeError(w, http.StatusUnprocessableEntity, err, nil, nil)
		default:
			writeError(w, http.StatusInternalServerError, err, nil, nil)
		}
		return
	}
	log.WithFields(log.Fields{"feed_id": feedID, "kind": req.Kind, "file": clip.File, "user": UserFromContext(r.Context())}).Info("repeated clip learned via the admin interface")
	writeJSON(w, clip)
}
