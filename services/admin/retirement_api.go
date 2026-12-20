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
	ApplyFeedAction(context.Context, string, int64, mgmtstore.FeedAction) (mgmtstore.FeedLifecycle, error)
}

// deletingMessage refuses to restore a feed whose permanent deletion has started.
const deletingMessage = "This feed's permanent deletion has started, so it cannot be restored. Open its deletion plan and confirm to finish it."

// ErrRetirementSchedule means the state committed but the running schedule could
// not be updated. A restart re-reads the durable state.
var ErrRetirementSchedule = errors.New("retirement state saved but schedule not applied")

type lifecycleActionPlan struct {
	Action  mgmtstore.FeedAction `json:"action"`
	Label   string               `json:"label"`
	Effects []string             `json:"effects"`
	safeguard.Seal
}

type retirementPlan struct {
	Feed    mgmtstore.FeedLifecycle `json:"feed"`
	Action  string                  `json:"action"`
	Effects []string                `json:"effects"`
	Actions []lifecycleActionPlan   `json:"actions"`
	safeguard.Seal
}

func actionLabel(action mgmtstore.FeedAction) string {
	switch action {
	case mgmtstore.ActionPause:
		return "Pause"
	case mgmtstore.ActionResume:
		return "Resume"
	case mgmtstore.ActionArchive:
		return "Archive"
	case mgmtstore.ActionUnpublish:
		return "Unpublish"
	case mgmtstore.ActionRepublish:
		return "Republish"
	case mgmtstore.ActionRetire:
		return "Retire"
	case mgmtstore.ActionRestore:
		return "Restore"
	default:
		return string(action)
	}
}

func actionEffects(action mgmtstore.FeedAction) []string {
	switch action {
	case mgmtstore.ActionPause:
		return []string{
			"Queued updates are cancelled and no new update starts.",
			"An update already running finishes before its schedule is removed.",
			"Publication access, media and history are unchanged.",
		}
	case mgmtstore.ActionResume:
		return []string{
			"The feed returns to its existing schedule without an immediate update or backlog download.",
			"The next scheduled run uses the feed's normal page-size limits.",
			"Publication access stays as it is; republish separately if the feed is unpublished.",
		}
	case mgmtstore.ActionArchive:
		return []string{
			"Queued updates are cancelled and no new update starts.",
			"Automatic retention cleanup is frozen while the feed is archived, so media is retained.",
			"Published access and history are unchanged; resume the feed to schedule updates again.",
		}
	case mgmtstore.ActionUnpublish:
		return []string{
			"Public RSS and enclosure access is disabled at the existing addresses.",
			"The feed is excluded from OPML, and its OPML preference is saved.",
			"Feed identity, configuration, media and history are retained.",
		}
	case mgmtstore.ActionRepublish:
		return []string{
			"Public RSS and enclosures return at their existing addresses and feed identity.",
			"OPML includes the feed again according to its saved preference.",
			"No media, configuration or history was removed.",
		}
	case mgmtstore.ActionRetire:
		return []string{
			"Queued updates are cancelled and no new update starts.",
			"An update already running finishes before its schedule is removed.",
			"The last published RSS and media stay available at their existing addresses.",
			"Restoring later returns the feed paused and unpublished with its OPML preference saved.",
		}
	case mgmtstore.ActionRestore:
		return []string{
			"The feed returns paused and unpublished with its identity, configuration, media and history intact.",
			"Publication stays disabled and the feed is excluded from OPML, with its OPML preference saved, until you explicitly resume and republish.",
			"The schedule returns without an immediate update or backlog download when the feed is resumed.",
		}
	default:
		return []string{"The feed lifecycle changes."}
	}
}

func planFeedAction(state mgmtstore.FeedLifecycle, action mgmtstore.FeedAction) (lifecycleActionPlan, error) {
	plan := lifecycleActionPlan{
		Action:  action,
		Label:   actionLabel(action),
		Effects: actionEffects(action),
	}
	var err error
	plan.Seal, err = safeguard.Plain(struct {
		Feed    mgmtstore.FeedLifecycle
		Action  mgmtstore.FeedAction
		Effects []string
	}{state, action, plan.Effects})
	return plan, err
}

func planRetirement(state mgmtstore.FeedLifecycle) (retirementPlan, error) {
	plan := retirementPlan{Feed: state, Actions: []lifecycleActionPlan{}}
	for _, action := range mgmtstore.AvailableFeedActions(state) {
		actionPlan, err := planFeedAction(state, action)
		if err != nil {
			return retirementPlan{}, err
		}
		plan.Actions = append(plan.Actions, actionPlan)
	}
	// Keep the original top-level retire/restore plan for existing clients.
	legacyAction := mgmtstore.ActionRetire
	if state.Retired() || state.Deleting() {
		legacyAction = mgmtstore.ActionRestore
	}
	legacy, err := planFeedAction(state, legacyAction)
	if err != nil {
		return retirementPlan{}, err
	}
	plan.Action = string(legacy.Action)
	plan.Effects = legacy.Effects
	plan.Seal = legacy.Seal
	return plan, nil
}

func (s *Server) registerRetirementRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/retirement", s.handleRetirement)
	for _, action := range []mgmtstore.FeedAction{
		mgmtstore.ActionPause, mgmtstore.ActionResume, mgmtstore.ActionArchive,
		mgmtstore.ActionUnpublish, mgmtstore.ActionRepublish, mgmtstore.ActionRetire, mgmtstore.ActionRestore,
	} {
		action := action
		mux.HandleFunc("POST /api/v1/feeds/{id}/"+string(action), func(w http.ResponseWriter, r *http.Request) {
			s.changeLifecycle(w, r, action)
		})
	}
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

func (s *Server) changeLifecycle(w http.ResponseWriter, r *http.Request, action mgmtstore.FeedAction) {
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
	if state.Deleting() {
		apierror.Write(w, r, apierror.Conflict(deletingMessage, ""))
		return
	}
	if err := mgmtstore.CheckFeedAction(state, action); err != nil {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindConflict, Message: "The feed state changed. Refresh the plan."})
		return
	}
	plan, err := planFeedAction(state, action)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if !checkSafeguard(w, r, plan.Seal, req) {
		return
	}
	updated, err := s.opts.Retirement.ApplyFeedAction(r.Context(), id, state.Revision, action)
	if errors.Is(err, mgmtstore.ErrFeedDeleting) {
		apierror.Write(w, r, apierror.Conflict(deletingMessage, ""))
		return
	}
	if errors.Is(err, mgmtstore.ErrRevisionConflict) || lifecycleConflict(err) {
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
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnavailable, Message: "The lifecycle outcome could not be confirmed. Updates for this feed are paused; restart Podsync to reconcile its saved state."})
		return
	}
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, updated)
}

func lifecycleConflict(err error) bool {
	return errors.Is(err, mgmtstore.ErrFeedAlreadyRetired) ||
		errors.Is(err, mgmtstore.ErrFeedNotRetired) ||
		errors.Is(err, mgmtstore.ErrFeedAlreadyPaused) ||
		errors.Is(err, mgmtstore.ErrFeedNotPaused) ||
		errors.Is(err, mgmtstore.ErrFeedAlreadyArchived) ||
		errors.Is(err, mgmtstore.ErrFeedAlreadyUnpublished) ||
		errors.Is(err, mgmtstore.ErrFeedNotUnpublished) ||
		errors.Is(err, mgmtstore.ErrFeedNotActive)
}
