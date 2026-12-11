package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/session"
	"github.com/mxpv/podsync/services/admin"
)

func TestManagementFileDefaultsBesideTheDatabase(t *testing.T) {
	cfg, err := loadConfigData("/etc/podsync/config.toml", []byte("[database]\ndir = \"/data/db\"\n"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join("/data", "management.db"), cfg.Database.ManagementFile, "same volume as the episode database")

	cfg, err = loadConfigData("/etc/podsync/config.toml", []byte("[server]\nport = 8080\n"))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join("/etc/podsync", "management.db"), cfg.Database.ManagementFile, "the default database is next to the config, so this is too")

	cfg, err = loadConfigData("/etc/podsync/config.toml", []byte("[database]\nmanagement_file = \"/srv/podsync.db\"\n"))
	require.NoError(t, err)
	assert.Equal(t, "/srv/podsync.db", cfg.Database.ManagementFile, "an explicit path wins")
}

func openManagementForTest(t *testing.T) *mgmtstore.Store {
	t.Helper()
	store, err := openManagementStore(context.Background(), filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func passwordAdmin(t *testing.T, password string) admin.Config {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	cfg := admin.Config{Enabled: true, Auth: admin.AuthPassword, PasswordHash: string(hash)}
	cfg.ApplyDefaults()
	return cfg
}

func TestEnsureRecoveryAdminFromPasswordHash(t *testing.T) {
	ctx := context.Background()
	store := openManagementForTest(t)
	cfg := passwordAdmin(t, "temporary-pw")

	require.NoError(t, ensureRecoveryAdmin(ctx, store, cfg))
	user, err := store.UserByName(ctx, "admin")
	require.NoError(t, err)
	assert.True(t, user.Recovery)
	assert.Equal(t, "administrator", user.Role)
	assert.Equal(t, cfg.PasswordHash, user.PasswordHash, "the existing hash moves into the account")

	// Later starts leave it alone, even if the configured hash changes.
	require.NoError(t, ensureRecoveryAdmin(ctx, store, passwordAdmin(t, "changed-pw")))
	user, err = store.UserByName(ctx, "admin")
	require.NoError(t, err)
	assert.Equal(t, cfg.PasswordHash, user.PasswordHash)
}

func TestEnsureRecoveryAdminWithoutAHash(t *testing.T) {
	ctx := context.Background()
	for _, enabled := range []bool{false, true} {
		store := openManagementForTest(t)
		cfg := admin.Config{Enabled: enabled, Auth: admin.AuthProxy}
		cfg.ApplyDefaults()
		require.NoError(t, ensureRecoveryAdmin(ctx, store, cfg))
		exists, err := store.HasRecoveryAdmin(ctx)
		require.NoError(t, err)
		assert.False(t, exists, "no hash, no account (admin enabled: %v)", enabled)
	}
}

// The recovery administrator signs in through the admin server built the way main builds it.
// It is a local account, so it works without any identity provider.
func TestRecoveryAdminCanSignIn(t *testing.T) {
	ctx := context.Background()
	store := openManagementForTest(t)
	cfg := passwordAdmin(t, "temporary-pw")
	require.NoError(t, ensureRecoveryAdmin(ctx, store, cfg))

	srv, err := admin.New(admin.Options{
		Config:   cfg,
		Schema:   &configschema.Schema{Type: "object"},
		Sessions: session.NewManager(store, session.AudienceAdmin),
		Users:    admin.StoreUsers{Store: store},
	})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "http://admin.example.com/api/v1/session", strings.NewReader(`{"username":"admin","password":"temporary-pw"}`))
	req.Header.Set("X-Podsync-Admin", "1")
	req.Header.Set("Origin", "http://admin.example.com")
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"role":"administrator"`)
}
