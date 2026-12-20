package admin

import (
	"context"
	"net/http"

	"github.com/mxpv/podsync/pkg/apierror"
)

// HistoryRetention is the management-owned retention policy for execution details.
type HistoryRetention interface {
	HistoryRetentionDays(context.Context) (int, error)
	SetHistoryRetentionDays(context.Context, int) error
}

func (s *Server) registerHistoryRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/history/settings", s.handleHistorySettings)
	mux.HandleFunc("PUT /api/v1/history/settings", s.handleSetHistorySettings)
}

func (s *Server) handleHistorySettings(w http.ResponseWriter, r *http.Request) {
	days, err := s.opts.HistoryRetention.HistoryRetentionDays(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]int{"retention_days": days})
}

func (s *Server) handleSetHistorySettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		RetentionDays int `json:"retention_days"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.RetentionDays < 1 || input.RetentionDays > 3650 {
		apierror.Write(w, r, apierror.Invalid("Choose between 1 and 3650 days.", map[string]string{"retention_days": "out of range"}))
		return
	}
	if err := s.opts.HistoryRetention.SetHistoryRetentionDays(r.Context(), input.RetentionDays); err != nil {
		apierror.Write(w, r, err)
		return
	}
	writeJSON(w, map[string]int{"retention_days": input.RetentionDays})
}
