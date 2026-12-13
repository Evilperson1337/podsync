package admin

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/recovery"
)

// RecoveryVault is the Recovery Vault as the admin API uses it; *recovery.Vault implements it.
// It offers no restore: applying one waits for the typed confirmation flow of P6-7.
type RecoveryVault interface {
	List(context.Context) ([]recovery.Backup, error)
	Create(context.Context) (recovery.Backup, error)
	Rehearsals(context.Context) ([]recovery.Rehearsal, error)
	Rehearse(context.Context, string) (recovery.Rehearsal, error)
	CheckSpace(string) error
	CanRehearse() bool
}

func (s *Server) registerRecoveryRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/recovery", s.handleRecovery)
	mux.HandleFunc("POST /api/v1/recovery/backups", s.handleCreateBackup)
	mux.HandleFunc("POST /api/v1/recovery/backups/{backup}/rehearse", s.handleRehearseBackup)
}

func (s *Server) handleRecovery(w http.ResponseWriter, r *http.Request) {
	backups := []recovery.Backup{}
	rehearsals := []recovery.Rehearsal{}
	enabled := s.opts.Recovery != nil
	canRehearse := false
	if enabled {
		var err error
		backups, err = s.opts.Recovery.List(r.Context())
		if err != nil {
			apierror.Write(w, r, err)
			return
		}
		rehearsals, err = s.opts.Recovery.Rehearsals(r.Context())
		if err != nil {
			apierror.Write(w, r, err)
			return
		}
		canRehearse = s.opts.Recovery.CanRehearse()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]interface{}{"enabled": enabled, "can_rehearse": canRehearse, "backups": backups, "rehearsals": rehearsals})
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	if s.opts.Recovery == nil {
		apierror.Write(w, r, apierror.Invalid("Recovery Vault is not configured.", nil))
		return
	}
	s.startRecoveryOperation(w, r, "backup", "Create encrypted backup", func(ctx context.Context) error {
		_, err := s.opts.Recovery.Create(ctx)
		return err
	})
}

func (s *Server) handleRehearseBackup(w http.ResponseWriter, r *http.Request) {
	if s.opts.Recovery == nil || !s.opts.Recovery.CanRehearse() {
		apierror.Write(w, r, apierror.Invalid("An external operator key is required to rehearse a restore.", nil))
		return
	}
	id := r.PathValue("backup")
	if err := s.opts.Recovery.CheckSpace(id); err != nil {
		var space *recovery.SpaceError
		switch {
		case errors.As(err, &space):
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindInsufficientStorage, Message: space.Error(), RequiredBytes: space.RequiredBytes, AvailableBytes: &space.AvailableBytes})
		case errors.Is(err, os.ErrNotExist):
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Backup not found."})
		default:
			apierror.Write(w, r, err)
		}
		return
	}
	s.startRecoveryOperation(w, r, "rehearse:"+id, "Rehearse restore", func(ctx context.Context) error {
		_, err := s.opts.Recovery.Rehearse(ctx, id)
		return err
	})
}

func (s *Server) startRecoveryOperation(w http.ResponseWriter, r *http.Request, key, label string, run func(context.Context) error) {
	// One vault job at a time avoids filling the disk with competing snapshot extractions.
	kind := operation.Kind("recovery-" + key)
	op, started := s.ops.Join("recovery-vault", operation.Spec{Kind: kind, Label: label, Owner: UserFromContext(r.Context())})
	if !started && op.Kind != kind {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindConflict, Message: "Another Recovery Vault operation is running: " + op.Label + ". Try again when it finishes."})
		return
	}
	if started {
		go func() {
			base := s.opts.WorkContext
			if base == nil {
				base = context.Background()
			}
			ctx, cancel := context.WithTimeout(base, 2*time.Hour)
			defer cancel()
			logTransition(op.ID, s.ops.Running(op.ID))
			if err := run(ctx); err != nil {
				log.WithError(err).WithField("operation", op.ID).Error("recovery operation failed")
				message := "Recovery operation failed: " + err.Error() + ". Live data was unchanged."
				logTransition(op.ID, s.ops.Fail(op.ID, message))
				return
			}
			logTransition(op.ID, s.ops.Succeed(op.ID))
		}()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, map[string]string{"operation_id": op.ID})
}
