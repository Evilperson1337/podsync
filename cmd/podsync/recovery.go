package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/recovery"
	"github.com/mxpv/podsync/pkg/restoregate"
	"github.com/mxpv/podsync/services/admin"
)

// runRecovery runs --backup or --rehearse-backup and returns the exit code. A backup needs
// Podsync stopped, like the other offline commands. A rehearsal opens no database and writes
// only inside the vault, so it may run beside a live server.
func runRecovery(ctx context.Context, path string, backup bool, rehearse string, out io.Writer) int {
	fail := func(err error) int {
		var space *recovery.SpaceError
		if errors.As(err, &space) {
			_ = json.NewEncoder(out).Encode(&apierror.Error{Kind: apierror.KindInsufficientStorage, Message: space.Error(), RequiredBytes: space.RequiredBytes, AvailableBytes: &space.AvailableBytes})
		} else {
			fmt.Fprintf(out, "Recovery operation failed: %v\nLive data was unchanged.\n", err)
		}
		return 1
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		return fail(err)
	}
	if cfg.Recovery.Directory == "" {
		return fail(fmt.Errorf("configure recovery.directory and recovery.recipient first"))
	}
	var storage fs.Storage
	switch cfg.Storage.Type {
	case "local":
		storage, err = fs.NewLocal(cfg.Storage.Local.DataDir, false)
	case "s3":
		storage, err = fs.NewS3(cfg.Storage.S3)
	default:
		err = fmt.Errorf("unknown storage type %q", cfg.Storage.Type)
	}
	if err != nil {
		return fail(err)
	}
	media, ok := storage.(fs.ArchiveStorage)
	if !ok {
		return fail(fmt.Errorf("storage does not support authenticated inventory"))
	}
	inventory := func(ctx context.Context, progress func(int, int)) ([]archive.Object, error) {
		return archive.Inventory(ctx, media, progress)
	}

	if !backup {
		vault, err := recovery.New(cfg.Recovery, nil, inventory)
		if err != nil {
			return fail(err)
		}
		result, err := vault.Rehearse(ctx, rehearse)
		if err != nil {
			return fail(err)
		}
		_ = json.NewEncoder(out).Encode(result)
		fmt.Fprintln(out, "Rehearsal passed in a separate private directory. Live data was unchanged; no restore was applied.")
		return 0
	}

	if _, err := os.Stat(cfg.Database.ManagementFile); err != nil {
		return fail(fmt.Errorf("management database: %w", err))
	}
	// The episode database lock is what tells a running server apart from a stopped one.
	database, err := db.NewBadger(&cfg.Database)
	if err != nil {
		return fail(fmt.Errorf("stop Podsync before creating a backup from the command line: %w", err))
	}
	defer database.Close()
	management, err := openManagementStore(ctx, cfg.Database.ManagementFile)
	if err != nil {
		return fail(err)
	}
	defer management.Close()
	vault, err := recovery.New(cfg.Recovery, management, inventory)
	if err != nil {
		return fail(err)
	}
	if err := vault.RemoveAbandoned(); err != nil {
		return fail(err)
	}
	result, err := vault.Create(ctx)
	if err != nil {
		return fail(err)
	}
	_ = json.NewEncoder(out).Encode(result)
	return 0
}

// runningVault is the Recovery Vault of a running Podsync. A restore holds the restore gate for
// the whole window, swaps the database under the open management store, reloads the restored
// feeds and settings, reconciles the scheduler gate and cron schedule, and verifies the restored
// management store and runtime. A failure after the swap swaps the preserved database back,
// reloads and reconciles the previous state, and resumes service. If rollback itself fails, the
// store and gate stay in maintenance until restart.
type runningVault struct {
	*recovery.Vault
	store     *mgmtstore.Store
	reload    func(reason string) (feedChanges, error)
	reconcile func(context.Context) error
	gate      *restoregate.Gate
	// verify is an optional post-cutover functional check, injected by tests or by main for the
	// configured schedule check.
	verify func(context.Context, recovery.Rehearsal) error
}

func (v runningVault) enterGate(reason string) {
	if v.gate == nil {
		return
	}
	v.gate.Enter()
	log.WithField("reason", reason).Info("restore gate active: scheduled updates, downloads, hooks and webhook deliveries are paused")
}

func (v runningVault) leaveGate(reason string) {
	if v.gate == nil {
		return
	}
	v.gate.Leave()
	log.WithField("reason", reason).Info("restore gate released: service resumes")
}

// Rehearse holds the restore gate for the whole rehearsal so scheduled downloads, hooks and
// webhook deliveries stay paused while the backup is decrypted and checked.
func (v runningVault) Rehearse(ctx context.Context, id string) (recovery.Rehearsal, error) {
	v.enterGate("rehearsal " + id)
	defer v.leaveGate("rehearsal " + id)
	return v.Vault.Rehearse(ctx, id)
}

func (v runningVault) Restore(ctx context.Context, id, expectedBackupSHA256 string) (recovery.Rehearsal, error) {
	v.enterGate("restore " + id)
	keepMaintenance := false
	defer func() {
		if keepMaintenance {
			log.WithField("backup", id).Error("restore maintenance remains active: scheduled updates, downloads, hooks and webhook deliveries stay paused until restart")
			return
		}
		if v.store != nil {
			v.store.ResumeService()
		}
		v.leaveGate("restore " + id)
	}()
	cutover := recovery.Cutover{
		Swap: func(ctx context.Context, replace func(string) error) error {
			v.store.HoldMaintenance()
			return v.store.Replace(ctx, replace)
		},
		AfterSwap: func(ctx context.Context, report recovery.Rehearsal) error {
			return v.applyRestored(ctx, report)
		},
		Rollback: func(ctx context.Context, preserved recovery.PreservedDatabase, cause error) error {
			return v.rollback(ctx, preserved, cause)
		},
	}
	report, err := v.RestoreCutover(ctx, id, expectedBackupSHA256, cutover)
	if err != nil && (errors.Is(err, recovery.ErrRestoreRollbackFailed) || errors.Is(err, recovery.ErrRestoreOutcomeUnknown)) {
		keepMaintenance = true
	}
	return report, err
}

// applyRestored verifies the restored database, reloads configuration and reconciles the schedule
// while the store stays in maintenance. Any failure here triggers automatic rollback.
func (v runningVault) applyRestored(ctx context.Context, report recovery.Rehearsal) error {
	if v.store != nil {
		if err := v.store.Validate(ctx); err != nil {
			return fmt.Errorf("restored management store failed validation: %w", err)
		}
	}
	if _, err := v.reload("restore"); err != nil {
		log.WithError(err).Error("the restored management database did not load its feeds and settings")
		return fmt.Errorf("%w: %w", recovery.ErrAppliedReloadFailed, err)
	}
	if err := v.reconcile(ctx); err != nil {
		log.WithError(err).Error("the restored management database did not reconcile with the running schedule")
		return fmt.Errorf("restored configuration did not reconcile: %w", err)
	}
	if v.verify != nil {
		if err := v.verify(ctx, report); err != nil {
			log.WithError(err).Error("post-restore functional verification failed")
			return fmt.Errorf("post-restore verification failed: %w", err)
		}
	}
	return nil
}

// rollback swaps the preserved pre-restore database back, validates it, reloads and reconciles the
// previous configuration while maintenance stays held. Any error leaves the process in maintenance.
func (v runningVault) rollback(ctx context.Context, preserved recovery.PreservedDatabase, cause error) error {
	log.WithError(cause).Warn("restore cutover failed after the database swap; rolling back to the preserved database")
	if v.store != nil {
		if err := v.store.Replace(ctx, func(string) error { return preserved.Rollback(ctx) }); err != nil {
			log.WithError(err).Error("restore rollback could not swap the previous management database back")
			return fmt.Errorf("swap previous management database back: %w", err)
		}
		if err := v.store.Validate(ctx); err != nil {
			log.WithError(err).Error("restore rollback reopened an invalid management database")
			return fmt.Errorf("validate rolled-back management store: %w", err)
		}
	}
	if _, err := v.reload("restore rollback"); err != nil {
		log.WithError(err).Error("previous feeds and settings did not load after restore rollback")
		return fmt.Errorf("reload previous configuration: %w", err)
	}
	if err := v.reconcile(ctx); err != nil {
		log.WithError(err).Error("previous feed schedules did not reconcile after restore rollback")
		return fmt.Errorf("reconcile previous schedule: %w", err)
	}
	return nil
}

// recoveryVaultOption avoids a typed nil pointer in the optional admin interface.
func recoveryVaultOption(vault *recovery.Vault, store *mgmtstore.Store, reload func(string) (feedChanges, error), reconcile func(context.Context) error, gate *restoregate.Gate, verify func(context.Context, recovery.Rehearsal) error) admin.RecoveryVault {
	if vault == nil {
		return nil
	}
	return runningVault{Vault: vault, store: store, reload: reload, reconcile: reconcile, gate: gate, verify: verify}
}
