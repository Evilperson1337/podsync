package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/override"
)

// MetadataReviews is the decision store used by the Metadata Review Studio.
type MetadataReviews interface {
	ReviewEnabled(context.Context, string) (bool, error)
	SetReviewEnabled(context.Context, string, bool) error
	Reviews(context.Context, string) ([]mgmtstore.Review, error)
	DecideReview(context.Context, override.Target, override.Field, int64, string, string) error
}

func (s *Server) registerMetadataReviewRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/metadata-review", s.handlePendingMetadataReviews)
	mux.HandleFunc("GET /api/v1/metadata-review/feeds/{id}", s.handleFeedMetadataReviews)
	mux.HandleFunc("PUT /api/v1/metadata-review/feeds/{id}", s.handleSetMetadataReviewMode)
	mux.HandleFunc("PUT /api/v1/metadata-review/feeds/{id}/episodes/{episode}/{field}", s.handleDecideMetadataReview)
}

func (s *Server) handlePendingMetadataReviews(w http.ResponseWriter, r *http.Request) {
	items, err := s.opts.Reviews.Reviews(r.Context(), "")
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if items == nil {
		items = []mgmtstore.Review{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"reviews": items})
}

func (s *Server) handleFeedMetadataReviews(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.feedConfigured(id) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."})
		return
	}
	enabled, err := s.opts.Reviews.ReviewEnabled(r.Context(), id)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	items, err := s.opts.Reviews.Reviews(r.Context(), id)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if items == nil {
		items = []mgmtstore.Review{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"enabled": enabled, "reviews": items})
}

func (s *Server) handleSetMetadataReviewMode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.feedConfigured(id) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."})
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Enabled == nil {
		apierror.Write(w, r, apierror.Invalid("Choose whether review is enabled.", map[string]string{"enabled": "required"}))
		return
	}
	if err := s.opts.Reviews.SetReviewEnabled(r.Context(), id, *req.Enabled); err != nil {
		apierror.Write(w, r, err)
		return
	}
	published, warning := s.republishMetadata(r.Context(), id)
	writeJSON(w, map[string]any{"enabled": *req.Enabled, "published": published, "warning": warning})
}

func (s *Server) handleDecideMetadataReview(w http.ResponseWriter, r *http.Request) {
	target := override.Target{FeedID: r.PathValue("id"), EpisodeID: r.PathValue("episode")}
	if !s.feedConfigured(target.FeedID) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."})
		return
	}
	field := override.Field(r.PathValue("field"))
	var req struct {
		Status   string `json:"status"`
		Revision int64  `json:"revision"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	err := s.opts.Reviews.DecideReview(r.Context(), target, field, req.Revision, req.Status, UserFromContext(r.Context()))
	switch {
	case errors.Is(err, mgmtstore.ErrReviewNotFound):
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Review field not found."})
		return
	case errors.Is(err, mgmtstore.ErrReviewConflict):
		items, readErr := s.opts.Reviews.Reviews(r.Context(), target.FeedID)
		if readErr != nil {
			apierror.Write(w, r, readErr)
			return
		}
		for _, item := range items {
			if item.EpisodeID == target.EpisodeID && item.Field == field {
				apierror.Write(w, r, apierror.Conflict("The proposed value changed. Review it again.", strconv.FormatInt(item.Revision, 10)))
				return
			}
		}
		apierror.Write(w, r, apierror.Conflict("The proposed value changed. Review it again.", ""))
		return
	case errors.Is(err, override.ErrInvalid):
		apierror.Write(w, r, apierror.Invalid("Choose a valid decision and current revision.", nil))
		return
	case err != nil:
		apierror.Write(w, r, err)
		return
	}
	published, warning := s.republishMetadata(r.Context(), target.FeedID)
	writeJSON(w, map[string]any{"status": req.Status, "revision": req.Revision + 1, "published": published, "warning": warning})
}

func (s *Server) republishMetadata(ctx context.Context, feedID string) (bool, string) {
	if s.opts.MetadataPublisher == nil {
		return false, "The decision was saved. Publication is unavailable until the next update."
	}
	if err := s.opts.MetadataPublisher.RepublishMetadata(ctx, feedID); err != nil {
		return false, "The decision was saved, but publishing failed. Retry after the issue is resolved."
	}
	return true, ""
}
