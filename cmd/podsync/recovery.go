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

// runningVault is the Recovery Vault of a running Podsync. A restore swaps the database under the
// open management store, which every part of Podsync shares. The restored feeds and settings
// are loaded like a SIGHUP; a failed reload requires an operator restart. Then reconcile makes
// the scheduler gate and cron schedule follow each feed's restored lifecycle, which the reload
// alone does not do for the gate.
type runningVault struct {
	*recovery.Vault
	store     *mgmtstore.Store
	reload    func(reason string) (feedChanges, error)
	reconcile func(context.Context) error
}

func (v runningVault) Restore(ctx context.Context, id, expectedBackupSHA256 string) (recovery.Rehearsal, error) {
	swapAndReload := func(ctx context.Context, replace func(string) error) error {
		v.store.HoldMaintenance()
		if err := v.store.Replace(ctx, replace); err != nil {
			if !errors.Is(err, mgmtstore.ErrReplaceOutcomeUnknown) {
				v.store.ResumeService()
			}
			return err
		}
		if _, err := v.reload("restore"); err != nil {
			log.WithError(err).Error("the backup was restored, but its feeds and settings could not be loaded; restart Podsync")
			return recovery.ErrAppliedReloadFailed
		}
		if err := v.reconcile(ctx); err != nil {
			log.WithError(err).Error("the backup was restored, but feed schedules could not be reconciled with it; restart Podsync")
		}
		v.store.ResumeService()
		return nil
	}
	return v.Vault.Restore(ctx, id, expectedBackupSHA256, swapAndReload)
}

// recoveryVaultOption avoids a typed nil pointer in the optional admin interface.
func recoveryVaultOption(vault *recovery.Vault, store *mgmtstore.Store, reload func(string) (feedChanges, error), reconcile func(context.Context) error) admin.RecoveryVault {
	if vault == nil {
		return nil
	}
	return runningVault{Vault: vault, store: store, reload: reload, reconcile: reconcile}
}
