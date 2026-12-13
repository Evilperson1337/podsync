package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/engine"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// testEngineRoom is a real Engine Room over store with two kept versions, 2026.02.01 running.
// Self-update is off, so it never fetches. used holds the path last handed to the downloader.
func testEngineRoom(t *testing.T, store *mgmtstore.Store) (*engine.Room, string, *atomic.Value) {
	t.Helper()
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "engines")
	name := "yt-dlp"
	if runtime.GOOS == "windows" {
		name = "yt-dlp.exe"
	}
	for i, id := range []string{"2026.01.01", "2026.02.01"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, id), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, id, name), []byte("#!/bin/sh\necho "+id+"\n"), 0o700))
		require.NoError(t, store.ApplyEngineChange(ctx, mgmtstore.EngineChange{
			Install: &mgmtstore.EngineVersion{ID: id, SHA256: "sum", InstalledAt: time.Date(2026, 12, 1, i, 0, 0, 0, time.UTC)},
			Active:  id,
			Events:  []mgmtstore.EngineEvent{{Action: mgmtstore.EngineInstalled, Version: id}},
		}))
	}
	used := &atomic.Value{}
	room, err := engine.Open(ctx, engine.Options{Store: store, Dir: dir, System: "/usr/bin/yt-dlp", Use: func(path string) { used.Store(path) }})
	require.NoError(t, err)
	return room, dir, used
}

func engineSnapshot(t *testing.T, body []byte) engine.Snapshot {
	t.Helper()
	var snapshot engine.Snapshot
	require.NoError(t, json.Unmarshal(body, &snapshot), string(body))
	return snapshot
}

func TestEngineRoomRollbackPinAndUnpin(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	admin := signIn(authz.RoleAdministrator)

	rec := serve(srv, requestFor("GET /api/v1/engine", admin))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	snapshot := engineSnapshot(t, rec.Body.Bytes())
	assert.False(t, snapshot.SelfUpdate, "self-update is off unless an administrator turns it on")
	assert.Equal(t, "2026.02.01", snapshot.Running)
	require.Len(t, snapshot.Versions, 3, "two kept versions and the deployment's binary")
	assert.Equal(t, "system", snapshot.Versions[2].ID)

	rec = confirmEngine(t, srv, "POST /api/v1/engine/versions/2026.01.01/rollback", admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	snapshot = engineSnapshot(t, rec.Body.Bytes())
	assert.Equal(t, "2026.01.01", snapshot.Running)
	assert.Equal(t, engine.Event{Action: "rolled_back", Version: "2026.01.01", Previous: "2026.02.01", Actor: "someone-administrator", RecordedAt: snapshot.History[0].RecordedAt}, snapshot.History[0])

	rec = confirmEngine(t, srv, "POST /api/v1/engine/versions/2026.02.01/pin", admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	snapshot = engineSnapshot(t, rec.Body.Bytes())
	assert.Equal(t, "2026.02.01", snapshot.Running)
	assert.True(t, snapshot.Versions[0].Pinned)

	rec = confirmEngine(t, srv, "POST /api/v1/engine/versions/system/rollback", admin)
	assert.Equal(t, http.StatusConflict, rec.Code, "a pin on another version refuses a rollback")
	assert.Equal(t, apierror.KindConflict, errorKind(t, rec))

	rec = confirmEngine(t, srv, "DELETE /api/v1/engine/pin", admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.False(t, engineSnapshot(t, rec.Body.Bytes()).Versions[0].Pinned)

	rec = confirmEngine(t, srv, "POST /api/v1/engine/versions/2020.01.01/rollback", admin)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, apierror.KindNotFound, errorKind(t, rec))
}

func TestEngineRoomRefusesAMissingBinary(t *testing.T) {
	var dir string
	srv, signIn := fullServerWith(t, nil, func(opts *Options, store *mgmtstore.Store) {
		opts.Engine, dir, _ = testEngineRoom(t, store)
	})
	admin := signIn(authz.RoleAdministrator)
	require.NoError(t, os.RemoveAll(filepath.Join(dir, "2026.01.01")))

	rec := confirmEngine(t, srv, "POST /api/v1/engine/versions/2026.01.01/rollback", admin)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, apierror.KindConflict, errorKind(t, rec))
	rec = serve(srv, requestFor("GET /api/v1/engine", admin))
	assert.Equal(t, "2026.02.01", engineSnapshot(t, rec.Body.Bytes()).Running, "nothing changed")
}

func TestEngineRoomRefusesListeners(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	listener := signIn(authz.RoleListener)
	for _, pattern := range []string{
		"GET /api/v1/engine",
		"POST /api/v1/engine/versions/2026.01.01/rollback",
		"POST /api/v1/engine/versions/2026.01.01/pin",
		"DELETE /api/v1/engine/pin",
	} {
		rec := serve(srv, requestFor(pattern, listener))
		assert.Equal(t, http.StatusForbidden, rec.Code, pattern)
	}
	rec := serve(srv, requestFor("GET /api/v1/engine", signIn(authz.RoleAdministrator)))
	assert.Equal(t, "2026.02.01", engineSnapshot(t, rec.Body.Bytes()).Running, "a listener changes nothing")
}

// confirmEngine sends an Engine Room change with the confirm flag and the current state's token.
func confirmEngine(t *testing.T, srv *Server, route string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	token := readSeal(t, serve(srv, requestFor("GET /api/v1/engine", cookie))).Token
	return sendJSON(t, srv, route, cookie, map[string]any{"confirmed": true, "token": token})
}

func TestEngineRoomChangesNeedThePlainConfirmation(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	admin := signIn(authz.RoleAdministrator)
	running := func() int {
		if engineSnapshot(t, serve(srv, requestFor("GET /api/v1/engine", admin)).Body.Bytes()).Running == "2026.02.01" {
			return 0
		}
		return 1
	}
	token := readSeal(t, serve(srv, requestFor("GET /api/v1/engine", admin))).Token
	assertPlainRefusals(t, srv, "POST /api/v1/engine/versions/2026.01.01/rollback", admin, token, running)

	// A pin made after the page loaded makes its token stale.
	require.Equal(t, http.StatusOK, confirmEngine(t, srv, "POST /api/v1/engine/versions/2026.02.01/pin", admin).Code)
	rec := sendJSON(t, srv, "DELETE /api/v1/engine/pin", admin, map[string]any{"confirmed": true, "token": token})
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.True(t, engineSnapshot(t, serve(srv, requestFor("GET /api/v1/engine", admin)).Body.Bytes()).Versions[0].Pinned)
}
