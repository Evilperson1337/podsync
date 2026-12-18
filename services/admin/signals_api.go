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
	ListIncidents(context.Context, int) ([]signal.Incident, error)
	ListIncidentPage(context.Context, int, int64, bool) ([]signal.Incident, bool, error)
	IncidentWindowSeconds(context.Context) (int, error)
	SetIncidentWindowSeconds(context.Context, int) error
	CloseIncident(context.Context, int64) (signal.Incident, error)
	SignalSettings(context.Context) (signal.Settings, error)
	SetSignalSettings(context.Context, signal.Settings) error
}

func (s *Server) registerSignalRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/signals", s.handleSignals)
	mux.HandleFunc("GET /api/v1/signals/settings", s.handleSignalSettings)
	mux.HandleFunc("PUT /api/v1/signals/settings", s.handleSignalSettings)
	mux.HandleFunc("POST /api/v1/signals/rules", s.handleSaveSignalRule)
	mux.HandleFunc("PUT /api/v1/signals/rules/{id}", s.handleSaveSignalRule)
	mux.HandleFunc("DELETE /api/v1/signals/rules/{id}", s.handleDeleteSignalRule)
	mux.HandleFunc("GET /api/v1/signals/incidents", s.handleIncidentPage)
	mux.HandleFunc("PUT /api/v1/signals/incidents/settings", s.handleIncidentSettings)
	mux.HandleFunc("POST /api/v1/signals/incidents/{id}/close", s.handleCloseIncident)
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
	incidents, more, err := s.opts.Signals.ListIncidentPage(r.Context(), 100, 0, false)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	windowSeconds, err := s.opts.Signals.IncidentWindowSeconds(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	settings, err := s.opts.Signals.SignalSettings(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		Catalogue     []signal.Definition `json:"catalogue"`
		Events        []signal.Event      `json:"events"`
		Rules         []signal.Rule       `json:"rules"`
		Incidents     []signal.Incident   `json:"incidents"`
		IncidentsMore bool                `json:"incidents_has_more"`
		WindowSeconds int                 `json:"incident_window_seconds"`
		Settings      signal.Settings     `json:"settings"`
	}{signal.Catalogue(), events, rules, incidents, more, windowSeconds, settings})
}

func (s *Server) handleSignalSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		settings, err := s.opts.Signals.SignalSettings(r.Context())
		if err != nil {
			apierror.Write(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, settings)
		return
	}
	var input struct {
		QuietHoursEnabled *bool `json:"quiet_hours_enabled"`
		QuietStartMinute  *int  `json:"quiet_start_minute"`
		QuietEndMinute    *int  `json:"quiet_end_minute"`
		CriticalFallback  *bool `json:"critical_fallback"`
		DigestHour        *int  `json:"digest_hour"`
	}
	if !decodeStrictJSON(w, r, &input) {
		return
	}
	settings, err := s.opts.Signals.SignalSettings(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if input.QuietHoursEnabled != nil {
		settings.QuietHoursEnabled = *input.QuietHoursEnabled
	}
	if input.QuietStartMinute != nil {
		settings.QuietStartMinute = *input.QuietStartMinute
	}
	if input.QuietEndMinute != nil {
		settings.QuietEndMinute = *input.QuietEndMinute
	}
	if input.CriticalFallback != nil {
		settings.CriticalFallback = *input.CriticalFallback
	}
	if input.DigestHour != nil {
		settings.DigestHour = *input.DigestHour
	}
	if err := settings.Validate(); err != nil {
		apierror.Write(w, r, apierror.Invalid(err.Error(), nil))
		return
	}
	if err := s.opts.Signals.SetSignalSettings(r.Context(), settings); err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleIncidentPage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Has("before_id") != query.Has("before_closed") {
		apierror.Write(w, r, apierror.Invalid("Both incident cursor fields are required.", nil))
		return
	}
	var beforeID int64
	var beforeClosed bool
	if query.Has("before_id") {
		var err error
		beforeID, err = strconv.ParseInt(query.Get("before_id"), 10, 64)
		if err != nil || beforeID <= 0 {
			apierror.Write(w, r, apierror.Invalid("Invalid incident cursor ID.", nil))
			return
		}
		beforeClosed, err = strconv.ParseBool(query.Get("before_closed"))
		if err != nil {
			apierror.Write(w, r, apierror.Invalid("Invalid incident cursor state.", nil))
			return
		}
	}
	incidents, more, err := s.opts.Signals.ListIncidentPage(r.Context(), 100, beforeID, beforeClosed)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		Incidents []signal.Incident `json:"incidents"`
		HasMore   bool              `json:"has_more"`
	}{incidents, more})
}

func (s *Server) handleIncidentSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		WindowSeconds int `json:"incident_window_seconds"`
	}
	if !decodeStrictJSON(w, r, &input) {
		return
	}
	if input.WindowSeconds < 1 || input.WindowSeconds > 604800 {
		apierror.Write(w, r, apierror.Invalid("Incident window must be from 1 second to 7 days.", nil))
		return
	}
	if err := s.opts.Signals.SetIncidentWindowSeconds(r.Context(), input.WindowSeconds); err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCloseIncident(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		apierror.Write(w, r, apierror.Invalid("Invalid incident ID.", nil))
		return
	}
	var input struct {
		Confirmed bool `json:"confirmed"`
	}
	if !decodeStrictJSON(w, r, &input) {
		return
	}
	if !input.Confirmed {
		apierror.Write(w, r, apierror.Invalid("Confirm before closing the incident.", nil))
		return
	}
	incident, err := s.opts.Signals.CloseIncident(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Incident not found."})
		return
	}
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, incident)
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
	var conflict *signal.RuleConflictError
	if errors.As(err, &conflict) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindConflict, Message: conflict.Error()})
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
