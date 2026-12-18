package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/recovery"
)

const knownBackup = "backup-20260101T000000Z-1.age"

type fakeVault struct {
	mu         sync.Mutex
	space      error
	created    int
	rehearsed  []string
	rehearsals []recovery.Rehearsal
	identity   bool
	block      chan struct{}
	failure    error
	restored   []string
}

func (f *fakeVault) List(context.Context) ([]recovery.Backup, error) {
	return []recovery.Backup{{ID: knownBackup, Size: 10}}, nil
}
func (f *fakeVault) Create(context.Context) (recovery.Backup, error) {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created++
	return recovery.Backup{ID: knownBackup}, nil
}
func (f *fakeVault) Rehearsals(context.Context) ([]recovery.Rehearsal, error) {
	return f.rehearsals, nil
}
func (f *fakeVault) Rehearse(_ context.Context, id string) (recovery.Rehearsal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rehearsed = append(f.rehearsed, id)
	return recovery.Rehearsal{BackupID: id}, f.failure
}
func (f *fakeVault) Restore(_ context.Context, id, _ string) (recovery.Rehearsal, error) {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restored = append(f.restored, id)
	return recovery.Rehearsal{BackupID: id}, f.failure
}
func (f *fakeVault) restores() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.restored...)
}
func (f *fakeVault) CheckSpace(id string) error {
	if id != knownBackup {
		return os.ErrNotExist
	}
	return f.space
}
func (f *fakeVault) CanRehearse() bool { return f.identity }

func operationState(t *testing.T, srv *Server, cookie *http.Cookie, accepted []byte) func() string {
	var body struct {
		OperationID string `json:"operation_id"`
	}
	require.NoError(t, json.Unmarshal(accepted, &body))
	return func() string {
		rec := serve(srv, requestFor("GET /api/v1/operations/"+body.OperationID, cookie))
		var op struct {
			State string `json:"state"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &op))
		return op.State
	}
}

func TestRecoveryVaultListsAndRunsBackupAndRehearsal(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	vault := &fakeVault{identity: true, rehearsals: []recovery.Rehearsal{{ID: "rehearsal-1", BackupID: knownBackup}}}
	srv.opts.Recovery = vault
	cookie := signIn(authz.RoleAdministrator)

	rec := serve(srv, requestFor("GET /api/v1/recovery", cookie))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.JSONEq(t, `{"enabled":true,"can_rehearse":true,
		"backups":[{"id":"`+knownBackup+`","size":10,"created_at":"0001-01-01T00:00:00Z"}],
		"rehearsals":[{"id":"rehearsal-1","backup_id":"`+knownBackup+`","backup_sha256":"","database_sha256":"","schema_version":0,"media_objects":0,"created_at":"0001-01-01T00:00:00Z"}]}`, rec.Body.String())

	rec = serve(srv, requestFor("POST /api/v1/recovery/backups", cookie))
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	require.Eventually(t, func() bool { return operationState(t, srv, cookie, rec.Body.Bytes())() == "succeeded" }, time.Second, time.Millisecond)
	vault.mu.Lock()
	assert.Equal(t, 1, vault.created)
	vault.mu.Unlock()

	rec = serve(srv, requestFor("POST /api/v1/recovery/backups/"+knownBackup+"/rehearse", cookie))
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	require.Eventually(t, func() bool { return operationState(t, srv, cookie, rec.Body.Bytes())() == "succeeded" }, time.Second, time.Millisecond)
	vault.mu.Lock()
	assert.Equal(t, []string{knownBackup}, vault.rehearsed)
	vault.mu.Unlock()

	rec = serve(srv, requestFor("POST /api/v1/recovery/backups/backup-missing.age/rehearse", cookie))
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, apierror.KindNotFound, errorKind(t, rec))
}

func TestRehearsalWithoutTwiceTheBackupSizeIsATypedRefusal(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	vault := &fakeVault{identity: true, space: &recovery.SpaceError{RequiredBytes: 2048, AvailableBytes: 1000}}
	srv.opts.Recovery = vault
	rec := serve(srv, requestFor("POST /api/v1/recovery/backups/"+knownBackup+"/rehearse", signIn(authz.RoleAdministrator)))

	require.Equal(t, http.StatusInsufficientStorage, rec.Code, rec.Body.String())
	var body struct {
		Error apierror.Error `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, apierror.KindInsufficientStorage, body.Error.Kind)
	assert.Equal(t, uint64(2048), body.Error.RequiredBytes)
	require.NotNil(t, body.Error.AvailableBytes)
	assert.Equal(t, uint64(1000), *body.Error.AvailableBytes)
	assert.Equal(t, "restore rehearsal requires 2048 free bytes; 1000 bytes are available", body.Error.Message)
	assert.Empty(t, vault.rehearsed, "nothing starts after a space refusal")
}

func TestRecoveryRoutesExplainAMissingVaultOrKey(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	srv.opts.Recovery = nil

	rec := serve(srv, requestFor("GET /api/v1/recovery", cookie))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"enabled":false,"can_rehearse":false,"backups":[],"rehearsals":[]}`, rec.Body.String())
	rec = serve(srv, requestFor("POST /api/v1/recovery/backups", cookie))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "not configured")

	srv.opts.Recovery = &fakeVault{}
	rec = serve(srv, requestFor("POST /api/v1/recovery/backups/"+knownBackup+"/rehearse", cookie))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "external operator key")
}

func TestRecoveryRoutesAreForAdministratorsOnly(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	vault := &fakeVault{identity: true}
	srv.opts.Recovery = vault
	for _, route := range []string{"GET /api/v1/recovery", "POST /api/v1/recovery/backups", "POST /api/v1/recovery/backups/" + knownBackup + "/rehearse",
		"GET /api/v1/recovery/backups/" + knownBackup + "/restore-plan", "POST /api/v1/recovery/backups/" + knownBackup + "/restore"} {
		rec := serve(srv, requestFor(route, signIn(authz.RoleListener)))
		assert.Equal(t, http.StatusForbidden, rec.Code, route)
		assert.Equal(t, apierror.KindForbidden, errorKind(t, rec), route)
	}
	assert.Zero(t, vault.created)
	assert.Empty(t, vault.rehearsed)
	assert.Empty(t, vault.restored)
}

func TestRecoveryVaultRunsOneOperationAtATime(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	vault := &fakeVault{identity: true, block: make(chan struct{}), failure: errors.New("media checksum verification failed; recorded objects are missing or changed")}
	srv.opts.Recovery = vault
	cookie := signIn(authz.RoleAdministrator)

	backup := serve(srv, requestFor("POST /api/v1/recovery/backups", cookie))
	require.Equal(t, http.StatusAccepted, backup.Code)
	again := serve(srv, requestFor("POST /api/v1/recovery/backups", cookie))
	require.Equal(t, http.StatusAccepted, again.Code)
	assert.JSONEq(t, backup.Body.String(), again.Body.String(), "asking twice follows the same backup")

	rehearse := serve(srv, requestFor("POST /api/v1/recovery/backups/"+knownBackup+"/rehearse", cookie))
	require.Equal(t, http.StatusConflict, rehearse.Code, "a rehearsal does not silently join a running backup")
	assert.Contains(t, rehearse.Body.String(), "Create encrypted backup")
	close(vault.block)
	require.Eventually(t, func() bool { return operationState(t, srv, cookie, backup.Body.Bytes())() == "succeeded" }, time.Second, time.Millisecond)

	rehearse = serve(srv, requestFor("POST /api/v1/recovery/backups/"+knownBackup+"/rehearse", cookie))
	require.Equal(t, http.StatusAccepted, rehearse.Code)
	require.Eventually(t, func() bool { return operationState(t, srv, cookie, rehearse.Body.Bytes())() == "failed" }, time.Second, time.Millisecond)
	var body struct {
		OperationID string `json:"operation_id"`
	}
	require.NoError(t, json.Unmarshal(rehearse.Body.Bytes(), &body))
	op := serve(srv, requestFor("GET /api/v1/operations/"+body.OperationID, cookie))
	assert.NotContains(t, op.Body.String(), "media checksum verification failed", "raw server errors stay in the log")
	assert.Contains(t, op.Body.String(), "Check the server log")
}

func rehearsedVault() *fakeVault {
	return &fakeVault{identity: true, rehearsals: []recovery.Rehearsal{{ID: "rehearsal-1", BackupID: knownBackup, CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}}}
}

const restoreRoute = "POST /api/v1/recovery/backups/" + knownBackup + "/restore"
const restorePlanRoute = "GET /api/v1/recovery/backups/" + knownBackup + "/restore-plan"

func TestRestorePlanComesFromAPassingRehearsal(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	vault := &fakeVault{identity: true}
	srv.opts.Recovery = vault

	rec := serve(srv, requestFor(restorePlanRoute, cookie))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "Rehearse this backup first")
	rec = sendJSON(t, srv, restoreRoute, cookie, map[string]string{"token": "x", "confirm": "restore " + knownBackup})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "no rehearsal, no plan, no restore")

	vault.rehearsals = rehearsedVault().rehearsals
	rec = serve(srv, requestFor(restorePlanRoute, cookie))
	seal := readSeal(t, rec)
	assert.Equal(t, "restore "+knownBackup, seal.Confirm)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	var plan struct {
		Backup    recovery.Backup    `json:"backup"`
		Rehearsal recovery.Rehearsal `json:"rehearsal"`
		Effects   []string           `json:"effects"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &plan))
	assert.Equal(t, knownBackup, plan.Backup.ID)
	assert.Equal(t, "rehearsal-1", plan.Rehearsal.ID)
	assert.NotEmpty(t, plan.Effects)

	rec = serve(srv, requestFor("GET /api/v1/recovery/backups/backup-20260101T000000Z-9.age/restore-plan", cookie))
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Empty(t, vault.restores())
}

func TestRestoreRefusesWithoutItsPlanAndTypedPhrase(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	vault := rehearsedVault()
	srv.opts.Recovery = vault
	seal := readSeal(t, serve(srv, requestFor(restorePlanRoute, cookie)))

	assertTypedRefusals(t, srv, restoreRoute, cookie, seal, func() int { return len(vault.restores()) })
	rec := sendJSON(t, srv, restoreRoute, cookie, map[string]string{"token": seal.Token, "confirm": knownBackup})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "the backup ID alone is not the phrase")

	// A newer rehearsal changes the plan, so the earlier token is stale.
	vault.mu.Lock()
	vault.rehearsals = append(vault.rehearsals, recovery.Rehearsal{ID: "rehearsal-2", BackupID: knownBackup, CreatedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)})
	vault.mu.Unlock()
	rec = sendJSON(t, srv, restoreRoute, cookie, map[string]string{"token": seal.Token, "confirm": seal.Confirm})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Empty(t, vault.restores())

	seal = readSeal(t, serve(srv, requestFor(restorePlanRoute, cookie)))
	rec = sendJSON(t, srv, restoreRoute, cookie, map[string]string{"token": seal.Token, "confirm": seal.Confirm})
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	require.Eventually(t, func() bool { return operationState(t, srv, cookie, rec.Body.Bytes())() == "succeeded" }, time.Second, time.Millisecond)
	assert.Equal(t, []string{knownBackup}, vault.restores())
}

func TestRestoreRefusesWhileAnyOperationRuns(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	vault := rehearsedVault()
	srv.opts.Recovery = vault
	seal := readSeal(t, serve(srv, requestFor(restorePlanRoute, cookie)))

	update, _ := srv.ops.Join("feed-update:news", operation.Spec{Kind: operation.KindFeedUpdate, Label: "Update news", Owner: operation.OwnerSystem})
	rec := sendJSON(t, srv, restoreRoute, cookie, map[string]string{"token": seal.Token, "confirm": seal.Confirm})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Update news")
	assert.Empty(t, vault.restores())

	require.NoError(t, srv.ops.Running(update.ID))
	require.NoError(t, srv.ops.Succeed(update.ID))
	rec = sendJSON(t, srv, restoreRoute, cookie, map[string]string{"token": seal.Token, "confirm": seal.Confirm})
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
}

func TestEveryRequestWaitsWhileTheStoreIsClosedForRestore(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	vault := rehearsedVault()
	srv.opts.Recovery = vault
	seal := readSeal(t, serve(srv, requestFor(restorePlanRoute, cookie)))

	srv.opts.StoreReplacing = func() bool { return true }
	for _, rec := range []*httptest.ResponseRecorder{
		sendJSON(t, srv, restoreRoute, cookie, map[string]string{"token": seal.Token, "confirm": seal.Confirm}),
		serve(srv, requestFor("GET /api/v1/recovery", cookie)),
		serve(srv, requestFor("GET /api/me", nil)),
	} {
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
		var body struct {
			Error apierror.Error `json:"error"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.True(t, body.Error.Maintenance)
	}
	assert.Empty(t, vault.restores())
}

func TestConcurrentRestoresRunOnce(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	vault := rehearsedVault()
	vault.block = make(chan struct{})
	srv.opts.Recovery = vault

	seal := readSeal(t, serve(srv, requestFor(restorePlanRoute, cookie)))
	body := `{"token":"` + seal.Token + `","confirm":"` + seal.Confirm + `"}`
	var wg sync.WaitGroup
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			serve(srv, requestFor(restorePlanRoute, cookie)) // plans are read while restores start
			req := requestFor(restoreRoute, cookie)
			req.Body = io.NopCloser(strings.NewReader(body))
			codes <- serve(srv, req).Code
		}()
	}
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	assert.Equal(t, map[int]int{http.StatusAccepted: 1, http.StatusConflict: 7}, counts)
	close(vault.block)
	assert.Eventually(t, func() bool { return len(vault.restores()) == 1 }, time.Second, time.Millisecond)
}

func TestRestoreFailureMessagesCoverRollbackAndMaintenance(t *testing.T) {
	for name, test := range map[string]struct {
		failure error
		want    string
	}{
		"rolled back": {
			failure: errors.Join(recovery.ErrRestoreRolledBack, errors.New("verification failed")),
			want:    "restore failed and was rolled back",
		},
		"rollback failed": {
			failure: errors.Join(recovery.ErrRestoreRollbackFailed, errors.New("rollback failed")),
			want:    "maintenance mode",
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv, signIn := fullServer(t, nil)
			cookie := signIn(authz.RoleAdministrator)
			vault := rehearsedVault()
			vault.failure = test.failure
			srv.opts.Recovery = vault
			seal := readSeal(t, serve(srv, requestFor(restorePlanRoute, cookie)))
			rec := sendJSON(t, srv, restoreRoute, cookie, map[string]string{"token": seal.Token, "confirm": seal.Confirm})
			require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
			var accepted struct {
				OperationID string `json:"operation_id"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &accepted))
			require.Eventually(t, func() bool { return operationState(t, srv, cookie, rec.Body.Bytes())() == "failed" }, time.Second, time.Millisecond)
			op := serve(srv, requestFor("GET /api/v1/operations/"+accepted.OperationID, cookie))
			require.Equal(t, http.StatusOK, op.Code, op.Body.String())
			var body struct {
				Error string `json:"error"`
			}
			require.NoError(t, json.Unmarshal(op.Body.Bytes(), &body))
			assert.Contains(t, strings.ToLower(body.Error), test.want)
			assert.NotContains(t, body.Error, "verification failed", "raw server errors are not sent to the browser")
		})
	}
}
