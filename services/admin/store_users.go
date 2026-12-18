package admin

import (
	"context"
	"errors"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// StoreUsers keeps local accounts in the management store.
type StoreUsers struct{ Store *mgmtstore.Store }

func fromStore(u mgmtstore.User) LocalUser {
	return LocalUser{Username: u.Username, PasswordHash: u.PasswordHash, Role: authz.Role(u.Role), Recovery: u.Recovery, Disabled: u.Disabled}
}

func storeError(err error) error {
	switch {
	case errors.Is(err, mgmtstore.ErrUserNotFound):
		return ErrNoSuchUser
	case errors.Is(err, mgmtstore.ErrUserExists):
		return ErrUserExists
	}
	return err
}

// LocalUser returns the account with that username, and whether there is one.
func (u StoreUsers) LocalUser(ctx context.Context, username string) (LocalUser, bool, error) {
	user, err := u.Store.UserByName(ctx, username)
	if errors.Is(err, mgmtstore.ErrUserNotFound) {
		return LocalUser{}, false, nil
	}
	if err != nil {
		return LocalUser{}, false, err
	}
	return fromStore(user), true, nil
}

// ListUsers returns every local account.
func (u StoreUsers) ListUsers(ctx context.Context) ([]LocalUser, error) {
	users, err := u.Store.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LocalUser, 0, len(users))
	for _, user := range users {
		out = append(out, fromStore(user))
	}
	return out, nil
}

// CreateUser adds an account.
func (u StoreUsers) CreateUser(ctx context.Context, username, passwordHash string, role authz.Role) error {
	return storeError(u.Store.CreateUser(ctx, username, passwordHash, string(role)))
}

// SetDisabled disables or re-enables an account.
func (u StoreUsers) SetDisabled(ctx context.Context, username string, disabled bool) error {
	return storeError(u.Store.SetUserDisabled(ctx, username, disabled))
}

// SetDisabledAndEndSessions atomically disables or re-enables an account and, when disabling,
// ends its sessions.
func (u StoreUsers) SetDisabledAndEndSessions(ctx context.Context, username string, disabled bool) error {
	return storeError(u.Store.SetUserDisabledAndEndSessions(ctx, username, disabled))
}

// SetPasswordHash replaces an account's password.
func (u StoreUsers) SetPasswordHash(ctx context.Context, username, passwordHash string) error {
	return storeError(u.Store.SetPasswordHash(ctx, username, passwordHash))
}

// SetPasswordHashAndEndSessions atomically replaces an account's password and ends its sessions.
func (u StoreUsers) SetPasswordHashAndEndSessions(ctx context.Context, username, passwordHash string) error {
	return storeError(u.Store.SetPasswordHashAndEndSessions(ctx, username, passwordHash))
}

// EndSessions signs the user out everywhere.
func (u StoreUsers) EndSessions(ctx context.Context, username string) error {
	_, err := u.Store.DeleteUserSessions(ctx, username)
	return err
}
