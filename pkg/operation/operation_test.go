package operation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
)

var (
	admin    = authz.Principal{User: "ada", Role: authz.RoleAdministrator, Authenticated: true}
	listener = authz.Principal{User: "lin", Role: authz.RoleListener, Authenticated: true}
	other    = authz.Principal{User: "otto", Role: authz.RoleListener, Authenticated: true}
	noRole   = authz.Principal{User: "nora", Authenticated: true}
)

// clock is a settable time source.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)} }

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

var allStates = []State{Queued, Running, Succeeded, Failed, Cancelled}

// moves are the registry's ways to change an operation, by the state each one moves to.
var moves = map[State]func(*Registry, string) error{
	Running:   (*Registry).Running,
	Succeeded: (*Registry).Succeed,
	Failed:    func(r *Registry, id string) error { return r.Fail(id, "broke") },
	Cancelled: (*Registry).Cancel,
}

// startIn returns an operation already in state s.
func startIn(t *testing.T, r *Registry, s State) string {
	t.Helper()
	op := r.Start(Spec{Kind: KindFeedUpdate, Label: "Update", Owner: "ada"})
	path := map[State][]State{
		Queued:    nil,
		Running:   {Running},
		Succeeded: {Running, Succeeded},
		Failed:    {Running, Failed},
		Cancelled: {Cancelled},
	}[s]
	for _, step := range path {
		require.NoError(t, moves[step](r, op.ID))
	}
	return op.ID
}

func TestTransitionTable(t *testing.T) {
	legal := map[[2]State]bool{
		{Queued, Running}:    true,
		{Queued, Failed}:     true,
		{Queued, Cancelled}:  true,
		{Running, Running}:   true,
		{Running, Succeeded}: true,
		{Running, Failed}:    true,
		{Running, Cancelled}: true,
	}
	for _, from := range allStates {
		for to, move := range moves {
			t.Run(fmt.Sprintf("%s to %s", from, to), func(t *testing.T) {
				r := NewRegistry(nil)
				id := startIn(t, r, from)
				err := move(r, id)
				got, _ := r.Get(admin, id)
				if legal[[2]State{from, to}] {
					require.NoError(t, err)
					assert.Equal(t, to, got.State)
				} else {
					assert.ErrorIs(t, err, ErrIllegalTransition)
					assert.Equal(t, from, got.State, "an illegal move changes nothing")
				}
			})
		}
	}
	// Nothing moves an operation back to queued: no method does it, and the table agrees.
	for _, from := range allStates {
		assert.False(t, canMove(from, Queued), "%s to queued", from)
	}
}

func TestTerminalStatesAreFinal(t *testing.T) {
	for _, s := range allStates {
		assert.Equal(t, s == Succeeded || s == Failed || s == Cancelled, s.Terminal(), s)
	}
}

func TestUnknownOperation(t *testing.T) {
	r := NewRegistry(nil)
	for to, move := range moves {
		assert.ErrorIs(t, move(r, "missing"), ErrNotFound, to)
	}
	assert.ErrorIs(t, r.Progress("missing", 0.5), ErrNotFound)
	_, ok := r.Get(admin, "missing")
	assert.False(t, ok)
}

func TestProgressAndErrors(t *testing.T) {
	c := newClock()
	r := NewRegistry(c.now)
	op := r.Start(Spec{Kind: KindSignatureJob, Label: "Scan", Owner: "ada"})
	assert.Equal(t, Queued, op.State)
	assert.Nil(t, op.Progress, "progress is unknown until reported")
	assert.Len(t, op.ID, 32, "128-bit hex ID")

	c.advance(time.Second)
	require.NoError(t, r.Progress(op.ID, 0.25))
	got, _ := r.Get(admin, op.ID)
	assert.Equal(t, Running, got.State, "reporting progress means it has started")
	require.NotNil(t, got.Progress)
	assert.Equal(t, 0.25, *got.Progress)
	assert.Equal(t, op.Created.Add(time.Second), got.Updated)

	require.NoError(t, r.Progress(op.ID, 7))
	got, _ = r.Get(admin, op.ID)
	assert.Equal(t, 1.0, *got.Progress, "clamped to 1")

	require.NoError(t, r.Fail(op.ID, "clip missing"))
	got, _ = r.Get(admin, op.ID)
	assert.Equal(t, Failed, got.State)
	assert.Equal(t, "clip missing", got.Error)

	*got.Progress = 0
	again, _ := r.Get(admin, op.ID)
	assert.Equal(t, 1.0, *again.Progress, "a snapshot does not share memory with the registry")
}

func TestJoinFollowsTheUnfinishedOperation(t *testing.T) {
	r := NewRegistry(nil)
	spec := Spec{Kind: KindFeedUpdate, Label: "Update show", Owner: "ada"}
	first, started := r.Join("feed:show", spec)
	assert.True(t, started)
	second, started := r.Join("feed:show", Spec{Kind: KindFeedUpdate, Label: "Update show", Owner: "bob"})
	assert.False(t, started)
	assert.Equal(t, first.ID, second.ID)
	assert.Equal(t, "ada", second.Owner, "joining does not change the owner")

	other, started := r.Join("feed:news", spec)
	assert.True(t, started)
	assert.NotEqual(t, first.ID, other.ID)

	require.NoError(t, r.Running(first.ID))
	require.NoError(t, r.Succeed(first.ID))
	third, started := r.Join("feed:show", spec)
	assert.True(t, started, "a finished operation gives up its key")
	assert.NotEqual(t, first.ID, third.ID)
}

func TestStartAloneWaitsForEveryOperationToFinish(t *testing.T) {
	r := NewRegistry(nil)
	update, _ := r.Join("feed:show", Spec{Kind: KindFeedUpdate, Owner: OwnerSystem})
	blocking, started := r.StartAlone("vault", Spec{Kind: "recovery-restore", Owner: "ada"})
	assert.False(t, started)
	assert.Equal(t, update.ID, blocking.ID)

	require.NoError(t, r.Running(update.ID))
	require.NoError(t, r.Fail(update.ID, "failed"))
	restore, started := r.StartAlone("vault", Spec{Kind: "recovery-restore", Owner: "ada"})
	require.True(t, started)
	joined, started := r.Join("vault", Spec{Kind: "recovery-backup", Owner: "ada"})
	assert.False(t, started, "the restore holds its key")
	assert.Equal(t, restore.ID, joined.ID)
}

func TestStartAloneRacesWithJoin(t *testing.T) {
	for i := 0; i < 50; i++ {
		tick := time.Unix(0, 0)
		r := NewRegistry(func() time.Time { tick = tick.Add(time.Second); return tick })
		var wg sync.WaitGroup
		var alone atomic.Bool
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, started := r.StartAlone("vault", Spec{Kind: "recovery-restore"})
			alone.Store(started)
		}()
		go func() { defer wg.Done(); r.Join("feed:show", Spec{Kind: KindFeedUpdate}) }()
		wg.Wait()
		if alone.Load() {
			ops := r.List(admin)
			require.Len(t, ops, 2)
			assert.Equal(t, Kind("recovery-restore"), ops[1].Kind, "a restore that started alone started first")
		}
	}
}

func TestDiscard(t *testing.T) {
	r := NewRegistry(nil)
	op, _ := r.Join("feed:gone", Spec{Kind: KindFeedUpdate, Owner: "ada"})
	r.Discard(op.ID)
	_, ok := r.Get(admin, op.ID)
	assert.False(t, ok)
	again, started := r.Join("feed:gone", Spec{Kind: KindFeedUpdate, Owner: "ada"})
	assert.True(t, started, "a discarded operation gives up its key")
	assert.NotEqual(t, op.ID, again.ID)
	r.Discard("missing")
}

func TestFinishedOperationsExpire(t *testing.T) {
	c := newClock()
	r := NewRegistry(c.now)
	done := startIn(t, r, Succeeded)
	running := startIn(t, r, Running)

	c.advance(FinishedFor - time.Second)
	_, ok := r.Get(admin, done)
	assert.True(t, ok, "kept for an hour after finishing")

	c.advance(2 * time.Second)
	_, ok = r.Get(admin, done)
	assert.False(t, ok, "dropped an hour after finishing")
	_, ok = r.Get(admin, running)
	assert.True(t, ok, "an unfinished operation is never dropped")
	assert.Len(t, r.List(admin), 1)
}

func TestFinishedOperationsAreCapped(t *testing.T) {
	c := newClock()
	r := NewRegistry(c.now)
	queued := r.Start(Spec{Kind: KindFeedUpdate, Owner: "ada"})
	var finished []string
	for i := 0; i < KeepFinished+5; i++ {
		c.advance(time.Millisecond)
		finished = append(finished, startIn(t, r, Cancelled))
	}
	r.Start(Spec{Kind: KindFeedUpdate, Owner: "ada"}) // writes prune

	list := r.List(admin)
	assert.Len(t, list, KeepFinished+2, "the cap plus every unfinished operation")
	for _, id := range finished[:5] {
		_, ok := r.Get(admin, id)
		assert.False(t, ok, "the oldest finished operations go first")
	}
	_, ok := r.Get(admin, finished[len(finished)-1])
	assert.True(t, ok)
	_, ok = r.Get(admin, queued.ID)
	assert.True(t, ok)
}

func TestVisible(t *testing.T) {
	own := Operation{Owner: "lin"}
	theirs := Operation{Owner: "otto"}
	unowned := Operation{}
	assert.True(t, Visible(admin, own), "administrators see every operation")
	assert.True(t, Visible(admin, unowned))
	assert.True(t, Visible(listener, own), "listeners see their own")
	assert.False(t, Visible(listener, theirs), "and not someone else's")
	assert.False(t, Visible(authz.Principal{Role: authz.RoleListener, Authenticated: true}, unowned), "an empty owner matches nobody")
	assert.False(t, Visible(noRole, Operation{Owner: "nora"}), "no role, no operations")
	assert.False(t, Visible(authz.Anonymous, unowned))
	assert.False(t, Visible(authz.Principal{User: "lin", Role: authz.RoleListener}, own), "signed in is required")

	system := Operation{Owner: OwnerSystem}
	assert.True(t, Visible(admin, system), "administrators see what the system started")
	assert.False(t, Visible(listener, system))
	namedLikeIt := authz.Principal{User: OwnerSystem, Role: authz.RoleListener, Authenticated: true}
	assert.False(t, Visible(namedLikeIt, system), "no listener owns what the system started, whatever their name")
}

func TestListIsNewestFirstAndFiltered(t *testing.T) {
	c := newClock()
	r := NewRegistry(c.now)
	a := r.Start(Spec{Kind: KindFeedUpdate, Owner: "lin"})
	c.advance(time.Second)
	b := r.Start(Spec{Kind: KindFeedUpdate, Owner: "otto"})
	c.advance(time.Second)
	cc := r.Start(Spec{Kind: KindFeedUpdate, Owner: "lin"})

	ids := func(ops []Operation) []string {
		out := make([]string, 0, len(ops))
		for _, op := range ops {
			out = append(out, op.ID)
		}
		return out
	}
	assert.Equal(t, []string{cc.ID, b.ID, a.ID}, ids(r.List(admin)))
	assert.Equal(t, []string{cc.ID, a.ID}, ids(r.List(listener)))
	assert.Empty(t, r.List(noRole))
	_, ok := r.Get(other, a.ID)
	assert.False(t, ok, "someone else's operation reads as missing")
}

func TestRegistryUnderConcurrency(t *testing.T) {
	r := NewRegistry(nil)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				op, _ := r.Join(fmt.Sprintf("k%d", j%4), Spec{Kind: KindFeedUpdate, Owner: "ada"})
				_ = r.Progress(op.ID, float64(j)/50)
				_ = r.Succeed(op.ID)
				r.List(admin)
				r.Get(listener, op.ID)
			}
		}()
	}
	wg.Wait()
	for _, op := range r.List(admin) {
		assert.True(t, op.State.Terminal(), "every operation finished")
	}
}

func serveOp(t *testing.T, h http.HandlerFunc, p authz.Principal, pattern, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(pattern, h)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req.WithContext(context.WithValue(req.Context(), principalKey{}, p)))
	return rec
}

type principalKey struct{}

func fromContext(ctx context.Context) authz.Principal {
	p, _ := ctx.Value(principalKey{}).(authz.Principal)
	return p
}

func TestListHandler(t *testing.T) {
	c := newClock()
	r := NewRegistry(c.now)
	mine := r.Start(Spec{Kind: KindFeedUpdate, Label: "Update show", Owner: "lin"})
	c.advance(time.Second)
	theirs := r.Start(Spec{Kind: KindSignatureJob, Label: "Scan", Owner: "otto"})
	h := ListHandler(r, fromContext)

	rec := serveOp(t, h, admin, "GET /api/v1/operations", "/api/v1/operations")
	require.Equal(t, http.StatusOK, rec.Code)
	var body struct {
		Operations []map[string]any `json:"operations"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Operations, 2)
	assert.Equal(t, theirs.ID, body.Operations[0]["id"], "newest first")
	assert.Equal(t, mine.ID, body.Operations[1]["id"])
	assert.Equal(t, "2026-12-11T09:00:00Z", body.Operations[1]["created_at"], "RFC 3339")
	assert.Nil(t, body.Operations[1]["progress"], "unknown progress is null")
	assert.Equal(t, "queued", body.Operations[1]["state"])

	rec = serveOp(t, h, listener, "GET /api/v1/operations", "/api/v1/operations")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Operations, 1, "a listener sees only their own")
	assert.Equal(t, mine.ID, body.Operations[0]["id"])

	assert.Equal(t, http.StatusUnauthorized, serveOp(t, h, authz.Anonymous, "GET /api/v1/operations", "/api/v1/operations").Code)
	assert.Equal(t, http.StatusForbidden, serveOp(t, h, noRole, "GET /api/v1/operations", "/api/v1/operations").Code)
}

func TestGetHandler(t *testing.T) {
	r := NewRegistry(nil)
	mine := r.Start(Spec{Kind: KindFeedUpdate, Label: "Update show", Owner: "lin"})
	theirs := r.Start(Spec{Kind: KindFeedUpdate, Label: "Update news", Owner: "otto"})
	require.NoError(t, r.Progress(mine.ID, 0.5))
	h := GetHandler(r, fromContext)
	get := func(p authz.Principal, id string) *httptest.ResponseRecorder {
		return serveOp(t, h, p, "GET /api/v1/operations/{id}", "/api/v1/operations/"+id)
	}

	rec := get(listener, mine.ID)
	require.Equal(t, http.StatusOK, rec.Code)
	var op Operation
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &op))
	assert.Equal(t, Running, op.State)
	assert.Equal(t, 0.5, *op.Progress)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

	assert.Equal(t, http.StatusOK, get(admin, theirs.ID).Code, "administrators read anyone's")
	unknown := get(listener, "0123456789abcdef0123456789abcdef")
	hidden := get(listener, theirs.ID)
	assert.Equal(t, http.StatusNotFound, unknown.Code)
	assert.Equal(t, http.StatusNotFound, hidden.Code, "someone else's operation is 404, not 403")
	assert.JSONEq(t, `{"kind":"not_found","message":"operation not found"}`, errorOf(t, hidden), "and reads exactly like a missing one")
	assert.JSONEq(t, errorOf(t, unknown), errorOf(t, hidden))
	assert.Equal(t, http.StatusUnauthorized, get(authz.Anonymous, mine.ID).Code)
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error json.RawMessage `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return string(body.Error)
}
