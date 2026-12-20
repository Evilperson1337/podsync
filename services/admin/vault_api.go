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
	"github.com/mxpv/podsync/pkg/safeguard"
)

// RecoveryVault is the Recovery Vault as the admin API uses it. Restore applies a backup to the
// running Podsync: it closes the management store only while the database file is swapped. An
// error after the swap can mean a reload failed or the replacement needs operator inspection
// (cmd/podsync wires *recovery.Vault and Store.Replace).
type RecoveryVault interface {
	List(context.Context) ([]recovery.Backup, error)
	Create(context.Context) (recovery.Backup, error)
	Rehearsals(context.Context) ([]recovery.Rehearsal, error)
	Rehearse(context.Context, string) (recovery.Rehearsal, error)
	Restore(context.Context, string, string) (recovery.Rehearsal, error)
	CheckSpace(string) error
	CanRehearse() bool
}

func (s *Server) registerRecoveryRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/recovery", s.handleRecovery)
	mux.HandleFunc("POST /api/v1/recovery/backups", s.handleCreateBackup)
	mux.HandleFunc("POST /api/v1/recovery/backups/{backup}/rehearse", s.handleRehearseBackup)
	mux.HandleFunc("GET /api/v1/recovery/backups/{backup}/restore-plan", s.handleRestoreBackupPlan)
	mux.HandleFunc("POST /api/v1/recovery/backups/{backup}/restore", s.handleRestoreBackup)
}

// restoreEffects is what every restore does, beyond replacing the database.
var restoreEffects = []string{
	"Scheduled updates, downloads, hooks and webhook deliveries are paused for the whole restore rehearsal and cutover, and resume after it succeeds or rolls back.",
	"The management database is replaced by the backup's: feeds, settings, users, sessions, the episode ledger and history go back to the time of the backup.",
	"Changes made after the backup are lost. The replaced database is kept beside it with a .pre-restore suffix.",
	"Media files and episode records are not changed.",
	"Feeds are rescheduled from the restored settings. Anyone whose session is not in the backup is signed out, possibly you.",
	"After the swap, Podsync validates the restored store, reloads and reconciles feeds and schedules, and verifies the result before declaring success.",
	"If reload, reconciliation or verification fails, Podsync swaps the previous database back and resumes the previous feeds and schedules. If rollback itself fails, it stays in maintenance mode until Podsync restarts.",
	"The admin interface answers 503 while the database is closed. If rollback cannot complete, it stays in maintenance mode until Podsync restarts.",
}

// restorePlan is the dry-run plan of a restore: the backup and the rehearsal that passed for it.
type restorePlan struct {
	Backup    recovery.Backup    `json:"backup"`
	Rehearsal recovery.Rehearsal `json:"rehearsal"`
	Effects   []string           `json:"effects"`
	safeguard.Seal
}

// restorePhrase is what a restore needs typed: a restore has no feed ID, so the backup ID stands in.
func restorePhrase(backupID string) string { return "restore " + backupID }

// planRestore builds the plan from the backup and its latest passing rehearsal. A backup that has
// not passed a rehearsal has no plan: the rehearsal is the restore's dry run.
func (s *Server) planRestore(w http.ResponseWriter, r *http.Request) (restorePlan, bool) {
	var plan restorePlan
	if s.opts.Recovery == nil || !s.opts.Recovery.CanRehearse() {
		apierror.Write(w, r, apierror.Invalid("An external operator key is required to restore a backup.", nil))
		return plan, false
	}
	id := r.PathValue("backup")
	backups, err := s.opts.Recovery.List(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return plan, false
	}
	found := false
	for _, backup := range backups {
		if backup.ID == id {
			plan.Backup, found = backup, true
		}
	}
	if !found {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Backup not found."})
		return plan, false
	}
	rehearsals, err := s.opts.Recovery.Rehearsals(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return plan, false
	}
	for _, rehearsal := range rehearsals {
		if rehearsal.BackupID == id && rehearsal.CreatedAt.After(plan.Rehearsal.CreatedAt) {
			plan.Rehearsal = rehearsal
		}
	}
	if plan.Rehearsal.ID == "" {
		apierror.Write(w, r, apierror.Invalid("Rehearse this backup first. A restore's dry-run plan comes from a passing rehearsal.", map[string]string{"backup": "not rehearsed"}))
		return plan, false
	}
	plan.Effects = restoreEffects
	plan.Seal, err = safeguard.Typed(struct {
		Backup    recovery.Backup
		Rehearsal recovery.Rehearsal
	}{plan.Backup, plan.Rehearsal}, restorePhrase(id))
	if err != nil {
		apierror.Write(w, r, err)
		return plan, false
	}
	return plan, true
}

func (s *Server) handleRestoreBackupPlan(w http.ResponseWriter, r *http.Request) {
	plan, ok := s.planRestore(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, plan)
}

// handleRestoreBackup applies a backup behind the shared safeguard: the plan's token and the typed
// phrase. It runs only when no other operation is unfinished, and the restore itself rehearses
// the backup again before anything is replaced.
func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	var req safeguard.Request
	if !decodeBody(w, r, &req) {
		return
	}
	plan, ok := s.planRestore(w, r)
	if !ok || !checkSafeguard(w, r, plan.Seal, req) {
		return
	}
	id := plan.Backup.ID
	if !s.checkRecoverySpace(w, r, id) {
		return
	}
	spec := operation.Spec{Kind: "recovery-restore", Label: "Restore " + id, Owner: UserFromContext(r.Context())}
	op, started := s.ops.StartAlone("recovery-vault", spec)
	if !started {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindConflict, Message: "A restore runs only when nothing else is running, and this is: " + op.Label + ". Try again when it finishes. Nothing was changed."})
		return
	}
	log.WithFields(log.Fields{"user": spec.Owner, "backup": id, "operation": op.ID}).Warn("admin: restore confirmed")
	s.runRecoveryOperation(op, func(ctx context.Context) error {
		_, err := s.opts.Recovery.Restore(ctx, id, plan.Rehearsal.BackupSHA256)
		return err
	})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, map[string]string{"operation_id": op.ID})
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
	if !s.checkRecoverySpace(w, r, id) {
		return
	}
	s.startRecoveryOperation(w, r, "rehearse:"+id, "Rehearse restore", func(ctx context.Context) error {
		_, err := s.opts.Recovery.Rehearse(ctx, id)
		return err
	})
}

// checkRecoverySpace refuses a rehearsal or restore without twice the backup's size free, with
// the typed 507 that states the space needed.
func (s *Server) checkRecoverySpace(w http.ResponseWriter, r *http.Request, id string) bool {
	err := s.opts.Recovery.CheckSpace(id)
	var space *recovery.SpaceError
	switch {
	case err == nil:
		return true
	case errors.As(err, &space):
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindInsufficientStorage, Message: space.Error(), RequiredBytes: space.RequiredBytes, AvailableBytes: &space.AvailableBytes})
	case errors.Is(err, os.ErrNotExist):
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Backup not found."})
	default:
		apierror.Write(w, r, err)
	}
	return false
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
		s.runRecoveryOperation(op, run)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, map[string]string{"operation_id": op.ID})
}

// runRecoveryOperation runs a vault job in the background and moves its operation. A failed
// backup or rehearsal leaves live data as it was. Restore errors can require operator inspection.
func (s *Server) runRecoveryOperation(op operation.Operation, run func(context.Context) error) {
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
			message := "Recovery operation failed. Check the server log."
			switch {
			case errors.Is(err, recovery.ErrRestoreRollbackFailed):
				message = "Restore failed and could not be rolled back. Podsync is in maintenance mode with updates, downloads, hooks and webhook deliveries paused; inspect the management database and restart Podsync."
			case errors.Is(err, recovery.ErrRestoreRolledBack):
				message = "Restore failed and was rolled back. Live data, feeds and schedules were preserved; service resumed."
			case errors.Is(err, recovery.ErrAppliedReloadFailed):
				message = "Backup restored, but running settings did not reload. Restart Podsync and inspect the restored settings."
			case errors.Is(err, recovery.ErrRestoreOutcomeUnknown):
				message = "Restore outcome needs inspection. Podsync is in maintenance mode; inspect the management database before restarting."
			case op.Kind == "recovery-restore":
				message = "Restore failed before anything was replaced. Live data was preserved; check the server log."
			}
			logTransition(op.ID, s.ops.Fail(op.ID, message))
			return
		}
		logTransition(op.ID, s.ops.Succeed(op.ID))
	}()
}
