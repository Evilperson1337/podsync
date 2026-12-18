package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/internal/logbuf"
	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/session"
)

// fullServer has every optional route group on, with the given signature backend. The returned
// function signs someone in with a role and returns their session cookie.
func fullServer(t *testing.T, signatures SignatureJobs) (*Server, func(authz.Role) *http.Cookie) {
	t.Helper()
	return fullServerWith(t, signatures, nil)
}

// fullServerWith is fullServer with its options changed by edit, which also receives the store.
func fullServerWith(t *testing.T, signatures SignatureJobs, edit func(*Options, *mgmtstore.Store)) (*Server, func(authz.Role) *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })

	cfg := Config{Enabled: true, Auth: AuthPassword, PasswordHash: hashOf(t, "basic-pw")}
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	sessions := session.NewManager(store, session.AudienceAdmin)
	opts := Options{
		Config: cfg, Runtime: fakeRuntime{}, DB: database, Version: "test", Schema: &configschema.Schema{Type: "object"},
		Store: sampleStore(), Files: &fakeFiles{}, Logs: logbuf.New(0), Signatures: signatures,
		Sessions: sessions, Users: StoreUsers{Store: store},
		Reviews:              store,
		HistoryRetention:     store,
		History:              store,
		Profiles:             store,
		Signals:              store,
		Webhooks:             store,
		Retirement:           store,
		Deletion:             &fakeDeletion{},
		Ledger:               &fakeLedger{},
		Archive:              &fakeArchive{},
		Recovery:             &fakeVault{identity: true},
		Publications:         store,
		PublicationRebuilder: &fakePublicationTools{},
		PublicationProber:    &fakePublicationTools{},
		DebugEndpoints:       true,
	}
	if edit != nil {
		edit(&opts, store)
	}
	if opts.Engine == nil {
		opts.Engine, _, _ = testEngineRoom(t, store)
	}
	srv, err := New(opts)
	require.NoError(t, err)
	signIn := func(role authz.Role) *http.Cookie {
		username := "someone-" + string(role)
		localRole := "administrator"
		if role == authz.RoleListener {
			localRole = "listener"
		}
		if err := store.CreateUser(ctx, username, "hash", localRole); err != nil && !errors.Is(err, mgmtstore.ErrUserExists) {
			require.NoError(t, err)
		}
		rec := httptest.NewRecorder()
		require.NoError(t, sessions.Start(ctx, rec, username, role, authz.MethodPassword))
		return rec.Result().Cookies()[0]
	}
	return srv, signIn
}

var wildcard = regexp.MustCompile(`\{[^}]*\}`)

// requestFor builds a request for a route pattern such as "POST /api/feeds/{id}/update".
func requestFor(pattern string, cookie *http.Cookie) *http.Request {
	method, path := http.MethodGet, pattern
	if i := strings.Index(pattern, " "); i > 0 {
		method, path = pattern[:i], pattern[i+1:]
	}
	path = wildcard.ReplaceAllString(path, "x")
	req := httptest.NewRequest(method, "http://admin.example.com"+path, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set(csrfHeader, "1")
		req.Header.Set("Origin", "http://admin.example.com")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return req
}

// Every admin route, collected from what the server actually registers, with each optional
// route group on. A route added later is covered without changing this test.
func everyRoute(t *testing.T) map[string]func(*testing.T) (*Server, func(authz.Role) *http.Cookie) {
	t.Helper()
	variants := map[string]func() SignatureJobs{
		"signatures": func() SignatureJobs { return &fakeSignatureJobs{} },
		"skip":       func() SignatureJobs { return &fakeSkipJobs{} },
		"audio":      func() SignatureJobs { return &fakeAudio{} },
		"learn":      func() SignatureJobs { return &fakeLearner{} },
		"reprocess":  func() SignatureJobs { return &fakeReprocessJobs{} },
		"recovery":   func() SignatureJobs { return &fakeRecoveryJobs{} },
	}
	routes := map[string]func(*testing.T) (*Server, func(authz.Role) *http.Cookie){}
	for _, newJobs := range variants {
		newJobs := newJobs
		build := func(t *testing.T) (*Server, func(authz.Role) *http.Cookie) { return fullServer(t, newJobs()) }
		srv, _ := build(t)
		for _, pattern := range srv.routes {
			routes[pattern] = build
		}
	}
	return routes
}

func sortedRoutes(routes map[string]func(*testing.T) (*Server, func(authz.Role) *http.Cookie)) []string {
	out := make([]string, 0, len(routes))
	for p := range routes {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func errorKind(t *testing.T, rec *httptest.ResponseRecorder) apierror.Kind {
	t.Helper()
	var body struct {
		Error struct {
			Kind apierror.Kind `json:"kind"`
		} `json:"error"`
		CorrelationID string `json:"correlation_id"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	assert.NotEmpty(t, body.CorrelationID, "every failure carries a correlation ID")
	return body.Error.Kind
}

func TestEveryAdminRouteIsAuthorized(t *testing.T) {
	routes := everyRoute(t)
	require.Greater(t, len(routes), 20, "the route list should cover the whole admin API")

	for _, pattern := range sortedRoutes(routes) {
		srv, signIn := routes[pattern](t)

		anonymous := serve(srv, requestFor(pattern, nil))
		assert.Equal(t, http.StatusUnauthorized, anonymous.Code, "%s without sign-in", pattern)
		assert.Equal(t, apierror.KindUnauthenticated, errorKind(t, anonymous), pattern)

		listener := serve(srv, requestFor(pattern, signIn(authz.RoleListener)))
		assert.Equal(t, http.StatusForbidden, listener.Code, "%s as a listener", pattern)
		assert.Equal(t, apierror.KindForbidden, errorKind(t, listener), pattern)

		noRole := serve(srv, requestFor(pattern, signIn(authz.RoleNone)))
		assert.Equal(t, http.StatusForbidden, noRole.Code, "%s with no role", pattern)

		admin := serve(srv, requestFor(pattern, signIn(authz.RoleAdministrator)))
		assert.NotEqual(t, http.StatusUnauthorized, admin.Code, "%s as an administrator", pattern)
		assert.NotEqual(t, http.StatusForbidden, admin.Code, "%s as an administrator", pattern)
	}
}

func TestAuthenticationFailuresAreTyped(t *testing.T) {
	srv, _ := newTestServer(t, proxyConfig(), nil)

	untrusted := httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil)
	untrusted.RemoteAddr = "203.0.113.9:1"
	rec := serve(srv, untrusted)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, apierror.KindForbidden, errorKind(t, rec))

	noUser := httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil)
	noUser.RemoteAddr = "10.0.0.2:1"
	rec = serve(srv, noUser)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, apierror.KindUnauthenticated, errorKind(t, rec))

	noCSRF := editorRequest(http.MethodPost, "/api/feeds/x/update", "", false)
	rec = serve(srv, noCSRF)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, apierror.KindForbidden, errorKind(t, rec))
}

func TestBasicChallengeStaysForBrowsers(t *testing.T) {
	srv, _ := newTestServer(t, Config{Enabled: true, Auth: AuthPassword, PasswordHash: passwordHash(t, "pw")}, nil)
	rec := serve(srv, httptest.NewRequest(http.MethodGet, "http://admin.example.com/api/me", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Header().Get("WWW-Authenticate"), "Basic")
	assert.Equal(t, apierror.KindUnauthenticated, errorKind(t, rec))
}

// Runtime metrics are diagnostics: only an administrator may read them.
func TestDebugVarsNeedAnAdministrator(t *testing.T) {
	srv, signIn := fullServer(t, &fakeSignatureJobs{})
	require.Contains(t, srv.routes, "GET /debug/vars", "debug endpoints on means the admin server registers them")

	anonymous := serve(srv, requestFor("GET /debug/vars", nil))
	assert.Equal(t, http.StatusUnauthorized, anonymous.Code)

	listener := serve(srv, requestFor("GET /debug/vars", signIn(authz.RoleListener)))
	assert.Equal(t, http.StatusForbidden, listener.Code)

	admin := serve(srv, requestFor("GET /debug/vars", signIn(authz.RoleAdministrator)))
	require.Equal(t, http.StatusOK, admin.Code)
	assert.Contains(t, admin.Body.String(), "cmdline")
}

func TestNoDebugVarsUnlessEnabled(t *testing.T) {
	srv, _ := newTestServer(t, proxyConfig(), nil)
	assert.NotContains(t, srv.routes, "GET /debug/vars")
}

// The new interface builds its navigation from the role /api/me reports.
func TestMeReportsTheRole(t *testing.T) {
	srv, signIn := fullServer(t, &fakeSignatureJobs{})
	rec := serve(srv, requestFor("GET /api/me", signIn(authz.RoleAdministrator)))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `"administrator"`, string(field(t, rec, "role")))

	// The reverse proxy and the Basic password stand for the administrator too.
	proxy, _ := newTestServer(t, proxyConfig(), nil)
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "alice")
	rec = serve(proxy, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `"administrator"`, string(field(t, rec, "role")))
}

func field(t *testing.T, rec *httptest.ResponseRecorder, name string) json.RawMessage {
	t.Helper()
	var body map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	require.Contains(t, body, name)
	return body[name]
}

func TestStateChangingAdminRequestsRefuseWhileARestoreRuns(t *testing.T) {
	active := false
	srv, signIn := fullServerWith(t, nil, func(opts *Options, _ *mgmtstore.Store) {
		opts.RestoreActive = func() bool { return active }
	})
	admin := signIn(authz.RoleAdministrator)
	active = true
	assert.Equal(t, http.StatusOK, serve(srv, requestFor("GET /api/me", admin)).Code)
	operations := serve(srv, requestFor("GET /api/v1/operations", admin))
	assert.Equal(t, http.StatusOK, operations.Code, "operation visibility stays available")
	for _, route := range []string{"POST /api/feeds/show/update", "POST /api/v1/recovery/backups"} {
		rec := serve(srv, requestFor(route, admin))
		assert.Equal(t, http.StatusConflict, rec.Code, route)
		assert.Contains(t, rec.Body.String(), "restore is in progress", route)
	}
}
