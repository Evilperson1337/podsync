package admin

import (
	"context"
	"net/http"
	"strconv"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

// EpisodeLedger is the update manager's inventory and policy boundary.
type EpisodeLedger interface {
	EpisodeLedger(context.Context, string) ([]update.LedgerEpisode, error)
	ChangeLedgerEpisode(context.Context, string, string, string, string, int64) (update.LedgerChange, error)
}

func (s *Server) registerLedgerRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/feeds/{id}/ledger", s.handleEpisodeLedger)
	mux.HandleFunc("PUT /api/v1/feeds/{id}/ledger/{episode}", s.handleLedgerAction)
}

func (s *Server) handleEpisodeLedger(w http.ResponseWriter, r *http.Request) {
	items, err := s.opts.Ledger.EpisodeLedger(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeLedgerError(w, r, err, 0)
		return
	}
	for i := range items {
		items[i].Reason = redactURLQueries(items[i].Reason)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"episodes": items})
}

func (s *Server) handleLedgerAction(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Action    string `json:"action"`
		Revision  *int64 `json:"revision"`
		Confirmed bool   `json:"confirmed"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	if input.Revision == nil || !input.Confirmed {
		apierror.Write(w, r, apierror.Invalid("Confirm the action and send the episode's current revision.", nil))
		return
	}
	result, err := s.opts.Ledger.ChangeLedgerEpisode(r.Context(), r.PathValue("id"), r.PathValue("episode"), input.Action, UserFromContext(r.Context()), *input.Revision)
	if err != nil {
		s.writeLedgerError(w, r, err, result.Revision)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, result)
}

func (s *Server) writeLedgerError(w http.ResponseWriter, r *http.Request, err error, revision int64) {
	var request *update.AudioRequestError
	switch {
	case errors.Is(err, model.ErrNotFound):
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed or episode not found."})
	case errors.Is(err, mgmtstore.ErrEpisodePolicyConflict):
		apierror.Write(w, r, apierror.Conflict("This episode changed. Review its current state before trying again.", strconv.FormatInt(revision, 10)))
	case errors.Is(err, mgmtstore.ErrInvalidHistory):
		apierror.Write(w, r, apierror.Invalid("Choose a valid action and revision.", nil))
	case errors.As(err, &request):
		apierror.Write(w, r, apierror.Invalid(request.Message, nil))
	default:
		apierror.Write(w, r, err)
	}
}
