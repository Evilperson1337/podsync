package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/services/update"
)

// newServerWithOperations is newTestServer with the operation registry shared with the schedule.
func newServerWithOperations(t *testing.T, runtime Runtime, ops *operation.Registry) *Server {
	t.Helper()
	database, err := db.NewBadger(&db.Config{Dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	cfg := proxyConfig()
	cfg.ApplyDefaults()
	require.NoError(t, cfg.Validate())
	srv, err := New(Options{Config: cfg, Runtime: runtime, DB: database, Version: "test", Schema: &configschema.Schema{Type: "object"}, Operations: ops})
	require.NoError(t, err)
	return srv
}

func adminRequest(srv *Server, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "alice")
	req.Header.Set(csrfHeader, "1")
	return serve(srv, req)
}

func TestScheduledFeedUpdateIsAnOperation(t *testing.T) {
	runtime := fakeRuntime{feeds: []FeedRuntime{{Config: &feed.Config{ID: "show"}}}, updates: map[string]update.RunWatcher{}}
	ops := operation.NewRegistry(nil)
	srv := newServerWithOperations(t, runtime, ops)
	read := func(id string) map[string]any {
		t.Helper()
		rec := adminRequest(srv, http.MethodGet, "/api/v1/operations/"+id)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var op map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &op))
		return op
	}

	var scheduled update.RunWatcher
	enqueue := func(w update.RunWatcher) (bool, error) { scheduled = w; return true, nil }
	op, queued, err := FollowFeedUpdate(ops, "show", operation.OwnerSystem, enqueue)
	require.NoError(t, err)
	assert.True(t, queued)
	got := read(op.ID)
	assert.Equal(t, "feed-update", got["kind"])
	assert.Equal(t, "show", got["feed_id"])
	assert.Equal(t, operation.OwnerSystem, got["owner"], "the schedule is not a user")
	assert.Equal(t, "queued", got["state"])

	rec := adminRequest(srv, http.MethodPost, "/api/feeds/show/update")
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"queued":false,"operation_id":"`+op.ID+`"}`, rec.Body.String(), "Update now follows the scheduled update")
	assert.NotContains(t, runtime.updates, "show", "and does not queue a second one")

	scheduled.RunStarted()
	assert.Equal(t, "running", read(op.ID)["state"])
	scheduled.RunFinished(errors.New(`Get "https://youtube.googleapis.com/?key=secret": refused`))
	got = read(op.ID)
	assert.Equal(t, "failed", got["state"])
	assert.Equal(t, updateFailed, got["error"], "the error can hold an API key, so it stays in the log")

	next, queued, err := FollowFeedUpdate(ops, "show", operation.OwnerSystem, enqueue)
	require.NoError(t, err)
	assert.True(t, queued)
	assert.NotEqual(t, op.ID, next.ID, "the next scheduled run is a new operation")
	scheduled.RunStarted()
	scheduled.RunFinished(nil)
	assert.Equal(t, "succeeded", read(next.ID)["state"])
}

func TestUpdateNowOwnsTheOperationAScheduledRunJoins(t *testing.T) {
	runtime := fakeRuntime{feeds: []FeedRuntime{{Config: &feed.Config{ID: "show"}}}, updates: map[string]update.RunWatcher{}}
	ops := operation.NewRegistry(nil)
	srv := newServerWithOperations(t, runtime, ops)

	rec := adminRequest(srv, http.MethodPost, "/api/feeds/show/update")
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	var body updateNowResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))

	op, queued, err := FollowFeedUpdate(ops, "show", operation.OwnerSystem, func(update.RunWatcher) (bool, error) {
		t.Fatal("the schedule queued a second update")
		return false, nil
	})
	require.NoError(t, err)
	assert.False(t, queued)
	assert.Equal(t, body.OperationID, op.ID)
	assert.Equal(t, "alice", op.Owner, "joining keeps the user who asked")
}

func TestFollowFeedUpdateDiscardsWhatCouldNotBeQueued(t *testing.T) {
	ops := operation.NewRegistry(nil)
	_, _, err := FollowFeedUpdate(ops, "show", operation.OwnerSystem, func(update.RunWatcher) (bool, error) {
		return false, ErrFeedNotFound
	})
	require.ErrorIs(t, err, ErrFeedNotFound)
	assert.Empty(t, ops.List(authz.Principal{Role: authz.RoleAdministrator, Authenticated: true}), "a refused update leaves no operation")
}

func TestSystemOperationsAreForAdministrators(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	op, _, err := FollowFeedUpdate(srv.ops, "show", operation.OwnerSystem, func(update.RunWatcher) (bool, error) { return true, nil })
	require.NoError(t, err)

	asAdmin := serve(srv, requestFor("GET /api/v1/operations", signIn(authz.RoleAdministrator)))
	require.Equal(t, http.StatusOK, asAdmin.Code, asAdmin.Body.String())
	assert.Contains(t, asAdmin.Body.String(), op.ID)

	for _, path := range []string{"/api/v1/operations", "/api/v1/operations/" + op.ID} {
		rec := serve(srv, requestFor("GET "+path, signIn(authz.RoleListener)))
		assert.Equal(t, http.StatusForbidden, rec.Code, path)
		assert.NotContains(t, rec.Body.String(), op.ID, path)
	}
}

// blockingUpdater holds every update until release is closed, so updates overlap.
type blockingUpdater struct {
	release chan struct{}
	mu      sync.Mutex
	runs    int
}

func (b *blockingUpdater) Update(ctx context.Context, _ *feed.Config) error {
	b.mu.Lock()
	b.runs++
	b.mu.Unlock()
	select {
	case <-b.release:
	case <-ctx.Done():
	}
	return nil
}

// schedulerRuntime is a Runtime whose UpdateNow queues on a real scheduler, as the binary's does.
type schedulerRuntime struct {
	fakeRuntime
	queue *update.Scheduler
	cfg   *feed.Config
}

func (r schedulerRuntime) UpdateNow(_ string, watch update.RunWatcher) (bool, error) {
	return r.queue.EnqueueWatched(r.cfg, watch), nil
}

// Update now and the schedule race for the same feed: whichever wins, there is one operation and
// one update.
func TestUpdateNowAndScheduleRace(t *testing.T) {
	cfg := &feed.Config{ID: "show"}
	updater := &blockingUpdater{release: make(chan struct{})}
	scheduler := update.NewScheduler(updater, 2, 16)
	ctx, cancel := context.WithCancel(context.Background())
	scheduler.Start(ctx)
	t.Cleanup(func() { cancel(); scheduler.Stop() })

	ops := operation.NewRegistry(nil)
	runtime := schedulerRuntime{fakeRuntime: fakeRuntime{feeds: []FeedRuntime{{Config: cfg}}}, queue: scheduler, cfg: cfg}
	srv := newServerWithOperations(t, runtime, ops)

	const each = 16
	ids := make(chan string, 2*each)
	var wg sync.WaitGroup
	for i := 0; i < each; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			op, _, err := FollowFeedUpdate(ops, cfg.ID, operation.OwnerSystem, func(w update.RunWatcher) (bool, error) {
				return scheduler.EnqueueWatched(cfg, w), nil
			})
			assert.NoError(t, err)
			ids <- op.ID
		}()
		go func() {
			defer wg.Done()
			rec := adminRequest(srv, http.MethodPost, "/api/feeds/show/update")
			assert.Equal(t, http.StatusAccepted, rec.Code)
			var body updateNowResponse
			assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			ids <- body.OperationID
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		seen[id] = true
	}
	require.Len(t, seen, 1, "every request follows one operation")

	admin := authz.Principal{Role: authz.RoleAdministrator, Authenticated: true}
	assert.Len(t, ops.List(admin), 1)
	close(updater.release)
	for id := range seen {
		assert.Eventually(t, func() bool {
			op, ok := ops.Get(admin, id)
			return ok && op.State == operation.Succeeded
		}, 5*time.Second, 10*time.Millisecond)
	}
	updater.mu.Lock()
	defer updater.mu.Unlock()
	assert.Equal(t, 1, updater.runs, "one update ran")
}

type restorePausedRuntime struct {
	fakeRuntime
}

func (restorePausedRuntime) UpdateNow(string, update.RunWatcher) (bool, error) {
	return false, ErrRestoreInProgress
}

func TestUpdateNowIsRefusedWhileARestoreRuns(t *testing.T) {
	runtime := restorePausedRuntime{fakeRuntime: fakeRuntime{feeds: []FeedRuntime{{Config: &feed.Config{ID: "show"}}}}}
	srv := newServerWithOperations(t, runtime, operation.NewRegistry(nil))
	rec := adminRequest(srv, http.MethodPost, "/api/feeds/show/update")
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "restore is in progress")
	assert.Contains(t, rec.Body.String(), "Nothing was changed")
	list := adminRequest(srv, http.MethodGet, "/api/v1/operations")
	require.Equal(t, http.StatusOK, list.Code)
	assert.JSONEq(t, `{"operations":[]}`, list.Body.String(), "a refused update starts no operation")
}
