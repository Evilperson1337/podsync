package admin

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/safeguard"
	"github.com/mxpv/podsync/services/update"
)

// Retirement changes a feed's durable lifecycle and its running schedule.
type Retirement interface {
	FeedLifecycles(context.Context) ([]mgmtstore.FeedLifecycle, error)
	FeedLifecycle(context.Context, string) (mgmtstore.FeedLifecycle, error)
	SetFeedRetired(context.Context, string, int64, bool) (mgmtstore.FeedLifecycle, error)
}

// deletingMessage refuses to restore a feed whose permanent deletion has started.
const deletingMessage = "This feed's permanent deletion has started, so it cannot be restored. Open its deletion plan and confirm to finish it."

// ErrRetirementSchedule means the state committed but the running schedule could
// not be updated. A restart re-reads the durable state.
var ErrRetirementSchedule = errors.New("retirement state saved but schedule not applied")

type retirementPlan struct {
	Feed    mgmtstore.FeedLifecycle `json:"feed"`
	Action  string                  `json:"action"`
	Effects []string                `json:"effects"`
	safeguard.Seal
}

func planRetirement(state mgmtstore.FeedLifecycle) (retirementPlan, error) {
	plan := retirementPlan{Feed: state}
	if state.Retired() {
		plan.Action = "restore"
		plan.Effects = []string{
			"The feed resumes its existing schedule without an immediate update or backlog download.",
			"The next scheduled run uses the feed's normal page-size limits.",
		}
	} else {
		plan.Action = "retire"
		plan.Effects = []string{
			"Queued updates are cancelled and no new update starts.",
			"An update already running finishes before its schedule is removed.",
			"The last published RSS and media stay available at their existing addresses.",
		}
	}
	var err error
	plan.Seal, err = safeguard.Plain(struct {
		Feed    mgmtstore.FeedLifecycle
		Action  string
		Effects []string
	}{plan.Feed, plan.Action, plan.Effects})
	return plan, err
}

func (s *Server) registerRetirementRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/retirement", s.handleRetirement)
	mux.HandleFunc("POST /api/v1/feeds/{id}/retire", s.handleRetireFeed)
	mux.HandleFunc("POST /api/v1/feeds/{id}/restore", s.handleRestoreFeed)
}

func (s *Server) handleRetirement(w http.ResponseWriter, r *http.Request) {
	states, err := s.opts.Retirement.FeedLifecycles(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	plans := make([]retirementPlan, 0, len(states))
	for _, state := range states {
		plan, err := planRetirement(state)
		if err != nil {
			apierror.Write(w, r, err)
			return
		}
		plans = append(plans, plan)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, struct {
		Feeds []retirementPlan `json:"feeds"`
	}{plans})
}

func (s *Server) handleRetireFeed(w http.ResponseWriter, r *http.Request) {
	s.changeRetirement(w, r, true)
}

func (s *Server) handleRestoreFeed(w http.ResponseWriter, r *http.Request) {
	s.changeRetirement(w, r, false)
}

func (s *Server) changeRetirement(w http.ResponseWriter, r *http.Request, retire bool) {
	var req safeguard.Request
	if !decodeBody(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	state, err := s.opts.Retirement.FeedLifecycle(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."})
		return
	}
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if retire == state.Retired() {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindConflict, Message: "The feed state changed. Refresh the plan."})
		return
	}
	if state.Deleting() {
		apierror.Write(w, r, apierror.Conflict(deletingMessage, ""))
		return
	}
	plan, err := planRetirement(state)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if !checkSafeguard(w, r, plan.Seal, req) {
		return
	}
	updated, err := s.opts.Retirement.SetFeedRetired(r.Context(), id, state.Revision, retire)
	if errors.Is(err, mgmtstore.ErrFeedDeleting) {
		apierror.Write(w, r, apierror.Conflict(deletingMessage, ""))
		return
	}
	if errors.Is(err, mgmtstore.ErrRevisionConflict) || errors.Is(err, mgmtstore.ErrFeedAlreadyRetired) || errors.Is(err, mgmtstore.ErrFeedNotRetired) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindConflict, Message: "The feed state changed. Refresh the plan."})
		return
	}
	if errors.Is(err, ErrRetirementSchedule) && updated.ID != "" {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, struct {
			Feed           mgmtstore.FeedLifecycle `json:"feed"`
			RuntimeWarning string                  `json:"runtime_warning"`
		}{updated, "Feed state was saved, but the running schedule could not be updated. Restart Podsync to reconcile it."})
		return
	}
	if errors.Is(err, update.ErrRetirementUncertain) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnavailable, Message: "The retirement outcome could not be confirmed. Updates for this feed are paused; restart Podsync to reconcile its saved state."})
		return
	}
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, updated)
}
