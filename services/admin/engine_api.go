package admin

import (
	"context"
	"errors"
	"net/http"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/engine"
)

// EngineRoom is the Engine Room as the admin API uses it; *engine.Room implements it. Self-update
// is not started here: it follows downloader.self_update, a management setting.
type EngineRoom interface {
	Snapshot(context.Context) (engine.Snapshot, error)
	Rollback(ctx context.Context, version, actor string) error
	Pin(ctx context.Context, version, actor string) error
	Unpin(ctx context.Context, actor string) error
}

func (s *Server) registerEngineRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/engine", s.handleEngine)
	mux.HandleFunc("POST /api/v1/engine/versions/{version}/rollback", s.handleEngineRollback)
	mux.HandleFunc("POST /api/v1/engine/versions/{version}/pin", s.handleEnginePin)
	mux.HandleFunc("DELETE /api/v1/engine/pin", s.handleEngineUnpin)
}

func (s *Server) handleEngine(w http.ResponseWriter, r *http.Request) {
	s.writeEngine(w, r)
}

func (s *Server) handleEngineRollback(w http.ResponseWriter, r *http.Request) {
	s.engineChange(w, r, "rolled back the downloader", func(ctx context.Context, actor string) error {
		return s.opts.Engine.Rollback(ctx, r.PathValue("version"), actor)
	})
}

func (s *Server) handleEnginePin(w http.ResponseWriter, r *http.Request) {
	s.engineChange(w, r, "pinned the downloader", func(ctx context.Context, actor string) error {
		return s.opts.Engine.Pin(ctx, r.PathValue("version"), actor)
	})
}

func (s *Server) handleEngineUnpin(w http.ResponseWriter, r *http.Request) {
	s.engineChange(w, r, "unpinned the downloader", s.opts.Engine.Unpin)
}

func (s *Server) engineChange(w http.ResponseWriter, r *http.Request, action string, change func(context.Context, string) error) {
	actor := UserFromContext(r.Context())
	if err := change(r.Context(), actor); err != nil {
		apierror.Write(w, r, engineError(err))
		return
	}
	log.WithFields(log.Fields{"user": actor, "version": r.PathValue("version")}).Info("admin: " + action)
	s.writeEngine(w, r)
}

func (s *Server) writeEngine(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.opts.Engine.Snapshot(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, snapshot)
}

// engineError types the Engine Room's refusals. A missing binary, a pin on another version and a
// deployment's custom binary are conflicts with the server's state; the caller cannot fix them by
// changing the request.
func engineError(err error) error {
	var pinned *engine.PinnedError
	switch {
	case errors.Is(err, engine.ErrUnknownVersion):
		return &apierror.Error{Kind: apierror.KindNotFound, Message: "The Engine Room does not keep that downloader version."}
	case errors.Is(err, engine.ErrMissingBinary):
		return &apierror.Error{Kind: apierror.KindConflict, Message: "That version's binary is missing from disk, so it cannot run. Choose another version."}
	case errors.As(err, &pinned):
		return &apierror.Error{Kind: apierror.KindConflict, Message: "Version " + pinned.Pinned + " is pinned. Unpin it first."}
	case errors.Is(err, engine.ErrCustomBinary):
		return &apierror.Error{Kind: apierror.KindConflict, Message: "The deployment sets downloader.custom_binary, which always runs. Versions cannot be changed here."}
	}
	return err
}
