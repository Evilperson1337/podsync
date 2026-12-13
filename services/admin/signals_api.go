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
	"github.com/mxpv/podsync/pkg/signal"
)

// Signals provides durable signal history and fixed-list rules to Signal Desk.
type Signals interface {
	ListSignals(context.Context, int) ([]signal.Event, error)
	ListSignalRules(context.Context) ([]signal.Rule, error)
	SaveSignalRule(context.Context, signal.Rule) (signal.Rule, error)
	DeleteSignalRule(context.Context, int64) error
}

func (s *Server) registerSignalRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/signals", s.handleSignals)
	mux.HandleFunc("POST /api/v1/signals/rules", s.handleSaveSignalRule)
	mux.HandleFunc("PUT /api/v1/signals/rules/{id}", s.handleSaveSignalRule)
	mux.HandleFunc("DELETE /api/v1/signals/rules/{id}", s.handleDeleteSignalRule)
}

func (s *Server) handleSignals(w http.ResponseWriter, r *http.Request) {
	events, err := s.opts.Signals.ListSignals(r.Context(), 100)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	rules, err := s.opts.Signals.ListSignalRules(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		Catalogue []signal.Definition `json:"catalogue"`
		Events    []signal.Event      `json:"events"`
		Rules     []signal.Rule       `json:"rules"`
	}{signal.Catalogue(), events, rules})
}

func (s *Server) handleSaveSignalRule(w http.ResponseWriter, r *http.Request) {
	var rule signal.Rule
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields() // expressions are deliberately not part of the rule language.
	if err := decoder.Decode(&rule); err != nil {
		apierror.Write(w, r, apierror.Invalid("Invalid rule JSON or unsupported field.", nil))
		return
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		apierror.Write(w, r, apierror.Invalid("Only one rule is allowed.", nil))
		return
	}
	if r.Method == http.MethodPut {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 || (rule.ID != 0 && rule.ID != id) {
			apierror.Write(w, r, apierror.Invalid("Invalid rule ID.", nil))
			return
		}
		rule.ID = id
	} else if rule.ID != 0 {
		apierror.Write(w, r, apierror.Invalid("A new rule must not have an ID.", nil))
		return
	}
	if err := rule.Validate(); err != nil {
		apierror.Write(w, r, apierror.Invalid(err.Error(), nil))
		return
	}
	saved, err := s.opts.Signals.SaveSignalRule(r.Context(), rule)
	if errors.Is(err, sql.ErrNoRows) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Rule not found."})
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

func (s *Server) handleDeleteSignalRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		apierror.Write(w, r, apierror.Invalid("Invalid rule ID.", nil))
		return
	}
	if err := s.opts.Signals.DeleteSignalRule(r.Context(), id); err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
