package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/pkg/audiobookshelf"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

type fakeRuntime struct {
	feeds   []FeedRuntime
	session RumbleSession
	// updates, when set, collects the watcher of each update UpdateNow is asked for, by feed.
	updates map[string]update.RunWatcher
}

func (r fakeRuntime) Feeds() []FeedRuntime { return r.feeds }

func (r fakeRuntime) RumbleSession() RumbleSession { return r.session }

func (r fakeRuntime) UpdateNow(feedID string, watch update.RunWatcher) (bool, error) {
	for _, f := range r.feeds {
		if f.Config.ID == feedID {
			if r.updates != nil {
				r.updates[feedID] = watch
			}
			return feedID != "busy", nil
		}
	}
	return false, ErrFeedNotFound
}

func passwordHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	return string(hash)
}

func newTestServer(t *testing.T, cfg Config, runtime Runtime) (*Server, db.Storage) {
	t.Helper()
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	if runtime == nil {
		runtime = fakeRuntime{}
	}
	srv, err := New(Options{Config: cfg, Runtime: runtime, DB: database, Version: "test", ConfigPath: "/app/config.toml", Schema: &configschema.Schema{Type: "object"}})
	require.NoError(t, err)
	return srv, database
}

func proxyConfig() Config {
	return Config{Enabled: true, Auth: AuthProxy, TrustedProxies: []string{"10.0.0.0/8", "192.168.1.5"}}
}

func serve(srv *Server, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	return rec
}

func TestConfigValidate(t *testing.T) {
	valid := []Config{
		{},
		{Enabled: false, Auth: "nonsense"},
		{Enabled: true, Port: 8081, Auth: AuthProxy, TrustedProxies: []string{"172.18.0.0/16", "::1"}},
		{Enabled: true, Port: 8081, Auth: AuthPassword, PasswordHash: passwordHash(t, "secret")},
	}
	for _, cfg := range valid {
		assert.NoError(t, cfg.Validate(), "%+v", cfg)
	}

	invalid := map[string]Config{
		"missing auth":        {Enabled: true, Port: 8081},
		"unknown auth":        {Enabled: true, Port: 8081, Auth: "oidc"},
		"proxy without list":  {Enabled: true, Port: 8081, Auth: AuthProxy},
		"bad proxy entry":     {Enabled: true, Port: 8081, Auth: AuthProxy, TrustedProxies: []string{"swag"}},
		"password no hash":    {Enabled: true, Port: 8081, Auth: AuthPassword},
		"password plain text": {Enabled: true, Port: 8081, Auth: AuthPassword, PasswordHash: "hunter2"},
		"bad port":            {Enabled: true, Port: 70000, Auth: AuthProxy, TrustedProxies: []string{"10.0.0.1"}},
	}
	for name, cfg := range invalid {
		assert.Error(t, cfg.Validate(), name)
	}

	cfg := Config{}
	cfg.ApplyDefaults()
	assert.Equal(t, DefaultPort, cfg.Port)
	assert.Equal(t, DefaultUserHeader, cfg.UserHeader)
	assert.Equal(t, DefaultUsername, cfg.Username)
}

func TestProxyAuth(t *testing.T) {
	srv, _ := newTestServer(t, proxyConfig(), nil)

	request := func(remote, user string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = remote
		if user != "" {
			req.Header.Set("Remote-User", user)
		}
		return serve(srv, req)
	}

	rec := request("10.1.2.3:5000", "alice")
	require.Equal(t, http.StatusOK, rec.Code)
	var me meResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
	assert.Equal(t, "alice", me.User)
	assert.Equal(t, AuthProxy, me.AuthMode)

	assert.Equal(t, http.StatusOK, request("192.168.1.5:5000", "bob").Code, "single trusted IP")
	assert.Equal(t, http.StatusForbidden, request("192.168.1.6:5000", "bob").Code, "untrusted peer is rejected even with the header")
	assert.Equal(t, http.StatusUnauthorized, request("10.1.2.3:5000", "").Code, "trusted peer without a user is rejected")

	// X-Forwarded-For must not grant trust.
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.RemoteAddr = "203.0.113.9:4000"
	req.Header.Set("X-Forwarded-For", "10.1.2.3")
	req.Header.Set("Remote-User", "mallory")
	assert.Equal(t, http.StatusForbidden, serve(srv, req).Code)
}

func TestProxyAuthCustomHeader(t *testing.T) {
	cfg := proxyConfig()
	cfg.UserHeader = "X-Forwarded-User"
	srv, _ := newTestServer(t, cfg, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "ignored")
	assert.Equal(t, http.StatusUnauthorized, serve(srv, req).Code)

	req.Header.Set("X-Forwarded-User", "carol")
	assert.Equal(t, http.StatusOK, serve(srv, req).Code)
}

func TestPasswordAuth(t *testing.T) {
	srv, _ := newTestServer(t, Config{Enabled: true, Auth: AuthPassword, PasswordHash: passwordHash(t, "correct horse")}, nil)

	request := func(user, password string, withAuth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = "192.0.2.10:1234"
		if withAuth {
			req.SetBasicAuth(user, password)
		}
		return serve(srv, req)
	}

	rec := request("", "", false)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Header().Get("WWW-Authenticate"), "Basic")

	assert.Equal(t, http.StatusOK, request("admin", "correct horse", true).Code)
	assert.Equal(t, http.StatusUnauthorized, request("admin", "wrong", true).Code)
	assert.Equal(t, http.StatusUnauthorized, request("root", "correct horse", true).Code)
}

func TestPasswordAuthNoChallengeForOwnPages(t *testing.T) {
	srv, _ := newTestServer(t, Config{Enabled: true, Auth: AuthPassword, PasswordHash: passwordHash(t, "correct horse")}, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	req.Header.Set(csrfHeader, "1")
	rec := serve(srv, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, rec.Header().Get("WWW-Authenticate"), "the page handles the 401; a challenge would open the browser's prompt")
}

// The shell's player cannot set the app header on its media requests. When the session ends
// mid-episode, the next range must not open the browser's password prompt over the page.
func TestPasswordAuthNoChallengeForMedia(t *testing.T) {
	srv, _ := newTestServer(t, Config{Enabled: true, Auth: AuthPassword, PasswordHash: passwordHash(t, "correct horse")}, nil)
	for name, header := range map[string][2]string{
		"ranged request":     {"Range", "bytes=0-"},
		"audio element":      {"Sec-Fetch-Dest", "audio"},
		"video element":      {"Sec-Fetch-Dest", "video"},
		"page navigation":    {"Sec-Fetch-Dest", "document"},
		"no browser headers": {"", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/feeds/show/episodes/e1/media", nil)
		req.RemoteAddr = "192.0.2.10:1234"
		if header[0] != "" {
			req.Header.Set(header[0], header[1])
		}
		rec := serve(srv, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, name)
		challenged := rec.Header().Get("WWW-Authenticate") != ""
		assert.Equal(t, name == "page navigation" || name == "no browser headers", challenged, name)
	}
}

func TestPasswordAuthLockout(t *testing.T) {
	srv, _ := newTestServer(t, Config{Enabled: true, Auth: AuthPassword, PasswordHash: passwordHash(t, "pw")}, nil)
	attempt := func(remote, password string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = remote
		req.SetBasicAuth("admin", password)
		return serve(srv, req).Code
	}
	// Decision 0014: five failures lock the account, from every address.
	for i := 0; i < 5; i++ {
		assert.Equal(t, http.StatusUnauthorized, attempt("192.0.2.20:1", "nope"))
	}
	assert.Equal(t, http.StatusTooManyRequests, attempt("192.0.2.20:1", "pw"), "locked out even with the right password")
	assert.Equal(t, http.StatusTooManyRequests, attempt("192.0.2.21:1", "pw"), "the account is locked from other addresses too")
}

func TestPasswordAuthAddressLimit(t *testing.T) {
	srv, _ := newTestServer(t, Config{Enabled: true, Auth: AuthPassword, PasswordHash: passwordHash(t, "pw")}, nil)
	attempt := func(remote, user, password string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = remote
		req.SetBasicAuth(user, password)
		return serve(srv, req).Code
	}
	// Twenty failures with made-up user names, so no account locks.
	for i := 0; i < 20; i++ {
		assert.Equal(t, http.StatusUnauthorized, attempt("192.0.2.30:1", "guess"+strconv.Itoa(i), "nope"))
	}
	assert.Equal(t, http.StatusTooManyRequests, attempt("192.0.2.30:1", "admin", "pw"), "the address has used its 20 attempts")
	assert.Equal(t, http.StatusOK, attempt("192.0.2.31:1", "admin", "pw"), "other addresses and the account are unaffected")

	// Successful requests do not use up the allowance, because Basic auth repeats on every request.
	for i := 0; i < 30; i++ {
		require.Equal(t, http.StatusOK, attempt("192.0.2.32:1", "admin", "pw"))
	}
}

func TestPasswordAuthTrustsForwardedAddressOnlyFromTrustedProxies(t *testing.T) {
	srv, _ := newTestServer(t, Config{Enabled: true, Auth: AuthPassword, PasswordHash: passwordHash(t, "pw"), TrustedProxies: []string{"10.0.0.0/8"}}, nil)
	attempt := func(remote, forwarded, user string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-For", forwarded)
		req.SetBasicAuth(user, "nope")
		return serve(srv, req).Code
	}
	// Behind the trusted proxy, each forwarded client has its own allowance.
	for i := 0; i < 20; i++ {
		attempt("10.0.0.2:1", "198.51.100.1", "guess"+strconv.Itoa(i))
	}
	assert.Equal(t, http.StatusTooManyRequests, attempt("10.0.0.2:1", "198.51.100.1", "other"))
	assert.Equal(t, http.StatusUnauthorized, attempt("10.0.0.2:1", "198.51.100.2", "other"), "a different forwarded client is not limited")
}

func TestRequireSameOrigin(t *testing.T) {
	handler := requireSameOrigin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	check := func(method string, headers map[string]string) int {
		req := httptest.NewRequest(method, "http://podsync-admin.example.com/api/thing", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	assert.Equal(t, http.StatusNoContent, check(http.MethodGet, nil), "reads need no token")
	assert.Equal(t, http.StatusForbidden, check(http.MethodPost, nil), "writes need the header")
	assert.Equal(t, http.StatusNoContent, check(http.MethodPost, map[string]string{csrfHeader: "1", "Origin": "https://podsync-admin.example.com"}))
	assert.Equal(t, http.StatusForbidden, check(http.MethodPost, map[string]string{csrfHeader: "1", "Origin": "https://evil.example.net"}))
	assert.Equal(t, http.StatusForbidden, check(http.MethodPut, map[string]string{csrfHeader: "1", "Sec-Fetch-Site": "cross-site"}))
}

func TestUIAndSecurityHeaders(t *testing.T) {
	srv, _ := newTestServer(t, proxyConfig(), nil)
	for _, path := range []string{"/", "/app.js", "/app.css", "/editor.js"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "10.0.0.2:1"
		req.Header.Set("Remote-User", "alice")
		rec := serve(srv, req)
		require.Equal(t, http.StatusOK, rec.Code, path)
		assert.Contains(t, rec.Header().Get("Content-Security-Policy"), "default-src 'self'", path)
		assert.Equal(t, "DENY", rec.Header().Get("X-Frame-Options"))
	}

	// Unauthenticated responses carry the headers too.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.1:1"
	rec := serve(srv, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Content-Security-Policy"))
}

func TestStatusEndpoint(t *testing.T) {
	next := time.Now().Add(time.Hour).UTC()
	runtime := fakeRuntime{feeds: []FeedRuntime{
		{Config: &feed.Config{ID: "zeta", URL: "https://example.com/z", Format: model.FormatVideo}, Schedule: "@every 6h0m0s"},
		{Config: &feed.Config{ID: "alpha", URL: "https://example.com/a", Format: model.FormatAudio,
			Audiobookshelf: audiobookshelf.FeedConfig{Enabled: true, Directory: "Alpha"}}, Schedule: "0 3 * * *", NextRun: next},
	}}
	srv, database := newTestServer(t, proxyConfig(), runtime)

	success := time.Now().Add(-2 * time.Hour).UTC()
	require.NoError(t, database.AddFeed(t.Context(), "alpha", &model.Feed{
		ID:            "alpha",
		Title:         "Alpha Show",
		LastSuccessAt: success,
		Episodes: []*model.Episode{
			{ID: "1", Status: model.EpisodePublished, AudiobookshelfLink: &model.HardlinkRecord{Path: "/p/1.mp3", Inode: 1}},
			{ID: "2", Status: model.EpisodePublished},
			{ID: "3", Status: model.EpisodeError},
		},
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "alice")
	rec := serve(srv, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

	var status Status
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &status))
	assert.Equal(t, "test", status.Version)
	assert.Equal(t, "/app/config.toml", status.ConfigPath)
	require.Len(t, status.Feeds, 2)
	assert.Equal(t, "alpha", status.Feeds[0].ID, "feeds are sorted by ID")

	alpha := status.Feeds[0]
	assert.True(t, alpha.Synced)
	assert.Equal(t, "Alpha Show", alpha.Title)
	assert.Equal(t, map[string]int{"published": 2, "error": 1}, alpha.Episodes)
	require.NotNil(t, alpha.NextRun)
	assert.WithinDuration(t, next, *alpha.NextRun, time.Second)
	require.NotNil(t, alpha.LastSuccessAt)
	require.NotNil(t, alpha.Audiobookshelf)
	assert.Equal(t, "Alpha", alpha.Audiobookshelf.Directory)
	assert.Equal(t, 1, alpha.Audiobookshelf.Linked)

	zeta := status.Feeds[1]
	assert.False(t, zeta.Synced, "a feed that never synced has no stored data")
	assert.Nil(t, zeta.NextRun)
	assert.Nil(t, zeta.Audiobookshelf)
	assert.Empty(t, zeta.Episodes)
}

func TestStatusRedactsURLAndFailureSecrets(t *testing.T) {
	runtime := fakeRuntime{feeds: []FeedRuntime{
		{Config: &feed.Config{ID: "rumble", URL: "https://rumble.example/feed?key=SYNTHETIC-URL-KEY", Format: model.FormatAudio}, Schedule: "@every 6h0m0s"},
	}}
	srv, database := newTestServer(t, proxyConfig(), runtime)
	failed := time.Now().Add(-time.Hour).UTC()
	require.NoError(t, database.AddFeed(t.Context(), "rumble", &model.Feed{
		ID:            "rumble",
		Title:         "Rumble Show",
		LastFailureAt: failed,
		LastFailure:   `Get "https://rumble.example/api?key=SYNTHETIC-FAILURE-KEY": 503`,
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "alice")
	rec := serve(srv, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "SYNTHETIC-FAILURE-KEY")
	assert.NotContains(t, rec.Body.String(), "SYNTHETIC-URL-KEY")
	var status Status
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &status))
	require.Len(t, status.Feeds, 1)
	assert.Equal(t, `Get "https://rumble.example/api?…": 503`, status.Feeds[0].LastFailure)
	assert.Equal(t, "https://rumble.example/feed?…", status.Feeds[0].URL)
}

func TestSchemaEndpoint(t *testing.T) {
	srv, _ := newTestServer(t, proxyConfig(), nil)
	req := httptest.NewRequest(http.MethodGet, "/api/schema", nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "alice")
	rec := serve(srv, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"type":"object"}`, strings.TrimSpace(rec.Body.String()))
}

func TestUpdateNowEndpoint(t *testing.T) {
	runtime := fakeRuntime{feeds: []FeedRuntime{
		{Config: &feed.Config{ID: "show"}},
		{Config: &feed.Config{ID: "busy"}},
	}, updates: map[string]update.RunWatcher{}}
	srv, _ := newTestServer(t, proxyConfig(), runtime)
	request := func(method, path string, csrf bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = "10.0.0.2:1"
		req.Header.Set("Remote-User", "alice")
		if csrf {
			req.Header.Set(csrfHeader, "1")
		}
		return serve(srv, req)
	}
	type accepted struct {
		Queued      bool   `json:"queued"`
		OperationID string `json:"operation_id"`
	}
	post := func(path string) accepted {
		t.Helper()
		rec := request(http.MethodPost, path, true)
		require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
		var body accepted
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Len(t, body.OperationID, 32)
		return body
	}
	operation := func(id string) map[string]any {
		t.Helper()
		rec := request(http.MethodGet, "/api/v1/operations/"+id, false)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var op map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &op))
		return op
	}

	assert.Equal(t, http.StatusForbidden, request(http.MethodPost, "/api/feeds/show/update", false).Code, "needs the same-origin header")

	show := post("/api/feeds/show/update")
	assert.True(t, show.Queued)
	op := operation(show.OperationID)
	assert.Equal(t, "queued", op["state"], "accepted, not complete")
	assert.Equal(t, "feed-update", op["kind"])
	assert.Equal(t, "alice", op["owner"])
	assert.Equal(t, "show", op["feed_id"], "the Library matches updates to feeds by feed_id")

	again := post("/api/feeds/show/update")
	assert.Equal(t, accepted{Queued: false, OperationID: show.OperationID}, again, "asking again follows the same update")

	runtime.updates["show"].RunStarted()
	assert.Equal(t, "running", operation(show.OperationID)["state"])
	runtime.updates["show"].RunFinished(nil)
	assert.Equal(t, "succeeded", operation(show.OperationID)["state"])

	next := post("/api/feeds/show/update")
	assert.NotEqual(t, show.OperationID, next.OperationID, "a finished update is not followed again")

	busy := post("/api/feeds/busy/update")
	assert.False(t, busy.Queued, "an update already queued is reported, not an error")
	runtime.updates["busy"].RunStarted()
	runtime.updates["busy"].RunFinished(errors.New(`Get "https://youtube.googleapis.com/?key=secret": refused`))
	op = operation(busy.OperationID)
	assert.Equal(t, "failed", op["state"])
	assert.Equal(t, updateFailed, op["error"], "the error can hold an API key, so it stays in the log")
	assert.NotContains(t, op["error"], "secret")

	assert.Equal(t, http.StatusNotFound, request(http.MethodPost, "/api/feeds/nope/update", true).Code)

	rec := request(http.MethodGet, "/api/v1/operations", false)
	require.Equal(t, http.StatusOK, rec.Code)
	var list struct {
		Operations []struct {
			ID string `json:"id"`
		} `json:"operations"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	ids := make([]string, 0, len(list.Operations))
	for _, op := range list.Operations {
		ids = append(ids, op.ID)
	}
	assert.Equal(t, []string{busy.OperationID, next.OperationID, show.OperationID}, ids, "newest first; a refused request leaves no operation")
	assert.Equal(t, http.StatusNotFound, request(http.MethodGet, "/api/v1/operations/0123456789abcdef0123456789abcdef", false).Code)
}
