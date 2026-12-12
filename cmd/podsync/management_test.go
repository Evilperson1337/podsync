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

	// A later start with the same hash leaves it alone.
	require.NoError(t, ensureRecoveryAdmin(ctx, store, cfg))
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

// podsyncStart is one run of Podsync's admin server over the management database at path, built
// the way main builds it: the store opens, the recovery administrator is ensured from cfg, and the
// server starts.
type podsyncStart struct {
	t     *testing.T
	store *mgmtstore.Store
	srv   *admin.Server
}

func startPodsync(t *testing.T, path string, cfg admin.Config) *podsyncStart {
	t.Helper()
	ctx := context.Background()
	store, err := openManagementStore(ctx, path)
	require.NoError(t, err)
	require.NoError(t, ensureRecoveryAdmin(ctx, store, cfg))
	srv, err := admin.New(admin.Options{
		Config:   cfg,
		Schema:   &configschema.Schema{Type: "object"},
		Sessions: session.NewManager(store, session.AudienceAdmin),
		Users:    admin.StoreUsers{Store: store},
	})
	require.NoError(t, err)
	return &podsyncStart{t: t, store: store, srv: srv}
}

func (p *podsyncStart) stop() { require.NoError(p.t, p.store.Close()) }

func (p *podsyncStart) do(method, path, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://admin.example.com"+path, strings.NewReader(body))
	req.Header.Set("X-Podsync-Admin", "1")
	req.Header.Set("Origin", "http://admin.example.com")
	req.RemoteAddr = "127.0.0.1:5000"
	if edit != nil {
		edit(req)
	}
	rec := httptest.NewRecorder()
	p.srv.Handler.ServeHTTP(rec, req)
	return rec
}

// signIn signs in on the sign-in page's API and returns the status and the session cookies.
func (p *podsyncStart) signIn(password string) (int, []*http.Cookie) {
	rec := p.do(http.MethodPost, "/api/v1/session", `{"username":"admin","password":"`+password+`"}`, nil)
	return rec.Code, rec.Result().Cookies()
}

func (p *podsyncStart) basic(password string) int {
	return p.do(http.MethodGet, "/api/me", "", func(r *http.Request) { r.SetBasicAuth("admin", password) }).Code
}

func (p *podsyncStart) session(cookies []*http.Cookie) int {
	return p.do(http.MethodGet, "/api/me", "", func(r *http.Request) {
		for _, c := range cookies {
			r.AddCookie(c)
		}
	}).Code
}

// First-run setup saves a new admin.password_hash. After a restart the sign-in page and HTTP Basic
// both take the new password and refuse the temporary one, and sessions from the temporary password
// end (P4-9).
func TestSetupPasswordWorksOnTheSignInPageAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "management.db")
	temporary := passwordAdmin(t, "temporary-password")

	first := startPodsync(t, path, temporary)
	code, cookies := first.signIn("temporary-password")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, http.StatusOK, first.session(cookies))
	first.stop()

	// Setup wrote this hash to the configuration file; Podsync restarts with it.
	setup := passwordAdmin(t, "chosen-in-setup")
	second := startPodsync(t, path, setup)
	defer second.stop()
	code, _ = second.signIn("chosen-in-setup")
	assert.Equal(t, http.StatusOK, code, "the sign-in page takes the setup password")
	code, _ = second.signIn("temporary-password")
	assert.Equal(t, http.StatusUnauthorized, code, "and refuses the temporary one")
	assert.Equal(t, http.StatusUnauthorized, second.session(cookies), "the temporary password's session ended")
	assert.Equal(t, http.StatusOK, second.basic("chosen-in-setup"))
	assert.Equal(t, http.StatusUnauthorized, second.basic("temporary-password"))
}

// A password changed on the Account page is the recovery administrator's own: a restart with the
// configured hash does not undo it.
func TestAccountPagePasswordSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "management.db")
	cfg := passwordAdmin(t, "chosen-in-setup")

	first := startPodsync(t, path, cfg)
	code, cookies := first.signIn("chosen-in-setup")
	require.Equal(t, http.StatusOK, code)
	rec := first.do(http.MethodPost, "/api/v1/session/password", `{"current_password":"chosen-in-setup","new_password":"changed-on-account-page"}`,
		func(r *http.Request) {
			for _, c := range cookies {
				r.AddCookie(c)
			}
		})
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	first.stop()

	second := startPodsync(t, path, cfg)
	defer second.stop()
	code, _ = second.signIn("changed-on-account-page")
	assert.Equal(t, http.StatusOK, code, "the Account page password still works")
	code, _ = second.signIn("chosen-in-setup")
	assert.Equal(t, http.StatusUnauthorized, code, "the configured hash did not replace it")
	assert.Equal(t, http.StatusOK, second.basic("chosen-in-setup"), "HTTP Basic keeps using admin.password_hash")
}
