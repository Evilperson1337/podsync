package main

import (
	"context"
	"errors"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/services/admin"
)

// openManagementStore opens the management database at startup, which applies any pending
// migrations. Each migration is preceded by a backup, and the backups are logged.
func openManagementStore(ctx context.Context, path string) (*mgmtstore.Store, error) {
	store, backups, err := mgmtstore.Open(ctx, path)
	for _, backup := range backups {
		log.Infof("Backed up the management database to %s before migrating it", backup)
	}
	return store, err
}

// ensureRecoveryAdmin creates the recovery administrator from admin.password_hash, once. On a
// first run that hash belongs to the temporary password Podsync generated, and on an existing
// password-mode installation it is the operator's own, so either way the account works with a
// password someone already has. Without a hash, no account can be created, so a warning says how
// to set one.
func ensureRecoveryAdmin(ctx context.Context, store *mgmtstore.Store, cfg admin.Config) error {
	if strings.TrimSpace(cfg.PasswordHash) == "" {
		if !cfg.Enabled {
			return nil
		}
		exists, err := store.HasRecoveryAdmin(ctx)
		if err != nil {
			return err
		}
		if !exists {
			log.Warn("No recovery administrator exists, so if your identity provider is down nobody can sign in to the admin interface. " +
				"Generate a password hash with podsync --hash-password and set it as admin.password_hash; Podsync creates the recovery administrator from it on the next start.")
		}
		return nil
	}
	created, err := store.EnsureRecoveryAdmin(ctx, cfg.Username, cfg.PasswordHash)
	if err != nil {
		return err
	}
	if created {
		log.Infof("Created the recovery administrator %q from admin.password_hash", cfg.Username)
	}
	return nil
}

// managementUsers lets the admin server look up local accounts in the management store.
type managementUsers struct{ store *mgmtstore.Store }

func (u managementUsers) LocalUser(ctx context.Context, username string) (admin.LocalUser, bool, error) {
	user, err := u.store.UserByName(ctx, username)
	if errors.Is(err, mgmtstore.ErrUserNotFound) {
		return admin.LocalUser{}, false, nil
	}
	if err != nil {
		return admin.LocalUser{}, false, err
	}
	return admin.LocalUser{Username: user.Username, PasswordHash: user.PasswordHash, Role: authz.Role(user.Role), Disabled: user.Disabled}, true, nil
}
