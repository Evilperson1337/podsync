package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

type Webhooks interface {
	ListWebhookDestinations(context.Context) ([]mgmtstore.WebhookDestination, error)
	SaveWebhookDestination(context.Context, mgmtstore.WebhookDestination) (mgmtstore.WebhookDestination, error)
	DeleteWebhookDestination(context.Context, int64) error
	WebhookMaxAttempts(context.Context) (int, error)
	SetWebhookMaxAttempts(context.Context, int) error
	ListWebhookDeliveries(context.Context, int) ([]mgmtstore.WebhookDelivery, error)
	ListWebhookAttempts(context.Context, int64) ([]mgmtstore.WebhookAttempt, error)
}

func (s *Server) registerWebhookRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/webhooks", s.handleWebhooks)
	mux.HandleFunc("POST /api/v1/webhooks", s.handleSaveWebhook)
	mux.HandleFunc("PUT /api/v1/webhooks/{id}", s.handleSaveWebhook)
	mux.HandleFunc("DELETE /api/v1/webhooks/{id}", s.handleDeleteWebhook)
	mux.HandleFunc("PUT /api/v1/webhooks/settings", s.handleWebhookSettings)
	mux.HandleFunc("GET /api/v1/webhooks/attempts/{id}", s.handleWebhookAttempts)
}

func decodeWebhookJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		apierror.Write(w, r, apierror.Invalid("Invalid webhook request or unsupported field.", nil))
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		apierror.Write(w, r, apierror.Invalid("Only one value is allowed.", nil))
		return false
	}
	return true
}

func (s *Server) handleWebhooks(w http.ResponseWriter, r *http.Request) {
	destinations, err := s.opts.Webhooks.ListWebhookDestinations(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	maxAttempts, err := s.opts.Webhooks.WebhookMaxAttempts(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	deliveries, err := s.opts.Webhooks.ListWebhookDeliveries(r.Context(), 100)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		Destinations []mgmtstore.WebhookDestination `json:"destinations"`
		MaxAttempts  int                            `json:"max_attempts"`
		Deliveries   []mgmtstore.WebhookDelivery    `json:"deliveries"`
	}{destinations, maxAttempts, deliveries})
}

func (s *Server) handleSaveWebhook(w http.ResponseWriter, r *http.Request) {
	var destination mgmtstore.WebhookDestination
	if !decodeWebhookJSON(w, r, &destination) {
		return
	}
	if r.Method == http.MethodPut {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 || (destination.ID != 0 && destination.ID != id) {
			apierror.Write(w, r, apierror.Invalid("Invalid webhook ID.", nil))
			return
		}
		destination.ID = id
	} else if destination.ID != 0 {
		apierror.Write(w, r, apierror.Invalid("A new webhook must not have an ID.", nil))
		return
	}
	if err := destination.Validate(); err != nil {
		apierror.Write(w, r, apierror.Invalid(err.Error(), nil))
		return
	}
	saved, err := s.opts.Webhooks.SaveWebhookDestination(r.Context(), destination)
	if errors.Is(err, sql.ErrNoRows) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Webhook not found."})
		return
	}
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if r.Method == http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, saved)
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		apierror.Write(w, r, apierror.Invalid("Invalid webhook ID.", nil))
		return
	}
	if err := s.opts.Webhooks.DeleteWebhookDestination(r.Context(), id); err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleWebhookSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		MaxAttempts int `json:"max_attempts"`
	}
	if !decodeWebhookJSON(w, r, &input) {
		return
	}
	if input.MaxAttempts < 1 || input.MaxAttempts > 32 {
		apierror.Write(w, r, apierror.Invalid("Attempts must be from 1 to 32.", nil))
		return
	}
	if err := s.opts.Webhooks.SetWebhookMaxAttempts(r.Context(), input.MaxAttempts); err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleWebhookAttempts(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		apierror.Write(w, r, apierror.Invalid("Invalid delivery ID.", nil))
		return
	}
	attempts, err := s.opts.Webhooks.ListWebhookAttempts(r.Context(), id)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, attempts)
}
