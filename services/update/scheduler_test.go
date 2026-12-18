package update

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/restoregate"
)

type schedulerTestUpdater struct {
	mu       sync.Mutex
	active   map[string]int
	maxTotal int
	total    int
	order    []string
	entered  chan string
	release  chan struct{}
	execIDs  []string
}

func (u *schedulerTestUpdater) Update(ctx context.Context, cfg *feed.Config) error {
	u.mu.Lock()
	if u.active == nil {
		u.active = map[string]int{}
	}
	u.active[cfg.ID]++
	u.total++
	if u.total > u.maxTotal {
		u.maxTotal = u.total
	}
	current := u.active[cfg.ID]
	u.order = append(u.order, cfg.ID)
	u.execIDs = append(u.execIDs, executionIDFromContext(ctx))
	u.mu.Unlock()

	if current > 1 {
		panic("same feed executed concurrently")
	}

	if u.entered != nil {
		u.entered <- cfg.ID
	}
	if u.release != nil {
		<-u.release
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	u.active[cfg.ID]--
	u.total--
	return nil
}

func TestSchedulerDeduplicatesQueuedAndRunningFeeds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	updater := &schedulerTestUpdater{entered: make(chan string, 4), release: make(chan struct{})}
	scheduler := NewScheduler(updater, 2, 4)
	scheduler.Start(ctx)
	t.Cleanup(scheduler.Stop)

	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-a"}))
	require.False(t, scheduler.Enqueue(&feed.Config{ID: "feed-a"}))
	<-updater.entered
	require.False(t, scheduler.Enqueue(&feed.Config{ID: "feed-a"}))

	updater.release <- struct{}{}
	time.Sleep(20 * time.Millisecond)
	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-a"}))
	updater.release <- struct{}{}
	time.Sleep(20 * time.Millisecond)

	assert.Equal(t, 0, scheduler.QueueDepth())
	assert.Equal(t, 0, scheduler.InFlight())
	assert.Equal(t, []string{"feed-a", "feed-a"}, updater.order)
}

// SCH-01: a schedule change that fires while the feed's run is in flight starts no second run of
// that feed, and the next run after it finishes is accepted.
func TestScheduleChangeDuringARunStartsNoOverlappingRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	updater := &schedulerTestUpdater{entered: make(chan string, 4), release: make(chan struct{})}
	scheduler := NewScheduler(updater, 2, 4)
	scheduler.Start(ctx)
	t.Cleanup(scheduler.Stop)

	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-a", UpdatePeriod: time.Hour}))
	<-updater.entered
	changed := &feed.Config{ID: "feed-a", CronSchedule: "*/5 * * * *"}
	assert.False(t, scheduler.Enqueue(changed), "the changed schedule's first tick is refused while the run is in flight")
	assert.Equal(t, 1, scheduler.InFlight())
	assert.Equal(t, 0, scheduler.QueueDepth())

	updater.release <- struct{}{}
	require.Eventually(t, func() bool { return scheduler.InFlight() == 0 }, time.Second, 5*time.Millisecond)
	require.True(t, scheduler.Enqueue(changed))
	<-updater.entered
	updater.release <- struct{}{}
	require.Eventually(t, func() bool { return scheduler.InFlight() == 0 }, time.Second, 5*time.Millisecond)

	updater.mu.Lock()
	defer updater.mu.Unlock()
	assert.Equal(t, []string{"feed-a", "feed-a"}, updater.order)
	assert.Equal(t, 1, updater.maxTotal, "the two runs never overlapped")
}

func TestSchedulerRunsDifferentFeedsConcurrently(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	updater := &schedulerTestUpdater{entered: make(chan string, 4), release: make(chan struct{})}
	scheduler := NewScheduler(updater, 2, 4)
	scheduler.Start(ctx)
	t.Cleanup(scheduler.Stop)

	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-a"}))
	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-b"}))

	first := <-updater.entered
	second := <-updater.entered
	assert.ElementsMatch(t, []string{"feed-a", "feed-b"}, []string{first, second})
	assert.Equal(t, 2, updater.maxTotal)

	updater.release <- struct{}{}
	updater.release <- struct{}{}
	time.Sleep(20 * time.Millisecond)

	assert.Equal(t, 0, scheduler.InFlight())
}

// TestSchedulerEnqueueDoesNotDeadlockOnFullQueue is a regression test for a deadlock where Enqueue
// held the scheduler's mutex while blocked sending to a full queue. Since a worker needs that same
// mutex (via finishFeed) to record completion and loop back to drain the queue, a single worker
// finishing its update while another goroutine's Enqueue call is blocked on a full queue would
// wedge the scheduler permanently: neither side could ever make progress.
func TestSchedulerEnqueueDoesNotDeadlockOnFullQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	updater := &schedulerTestUpdater{entered: make(chan string, 4), release: make(chan struct{}, 4)}
	scheduler := NewScheduler(updater, 1, 1)
	scheduler.Start(ctx)
	t.Cleanup(scheduler.Stop)

	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-a"}))
	<-updater.entered // worker has dequeued feed-a and is now blocked inside Update

	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-b"})) // fills the size-1 queue buffer

	enqueuedC := make(chan bool, 1)
	go func() { enqueuedC <- scheduler.Enqueue(&feed.Config{ID: "feed-c"}) }() // blocks: queue full, worker busy

	// Give the feed-c Enqueue call time to actually block on the full channel before releasing feed-a.
	time.Sleep(20 * time.Millisecond)
	updater.release <- struct{}{} // let feed-a's Update return, triggering finishFeed

	select {
	case ok := <-enqueuedC:
		require.True(t, ok)
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler deadlocked: Enqueue never returned after a worker finished its update")
	}

	<-updater.entered // feed-b starts
	updater.release <- struct{}{}
	<-updater.entered // feed-c starts
	updater.release <- struct{}{}
}

func TestRetirementSkipsQueuedItemSentAfterRestore(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updater := &schedulerTestUpdater{entered: make(chan string, 4), release: make(chan struct{}, 4)}
	scheduler := NewScheduler(updater, 1, 1)
	scheduler.Start(ctx)
	t.Cleanup(scheduler.Stop)

	require.True(t, scheduler.Enqueue(&feed.Config{ID: "running"}))
	require.Equal(t, "running", <-updater.entered)
	require.True(t, scheduler.Enqueue(&feed.Config{ID: "buffered"}))
	oldSent := make(chan bool, 1)
	go func() { oldSent <- scheduler.Enqueue(&feed.Config{ID: "target"}) }()
	require.Eventually(t, func() bool { return scheduler.QueueDepth() == 2 }, time.Second, time.Millisecond)
	require.False(t, scheduler.Retire("target", nil))
	require.True(t, scheduler.Blocked("target"))
	scheduler.Restore("target")
	newSent := make(chan bool, 1)
	go func() { newSent <- scheduler.Enqueue(&feed.Config{ID: "target"}) }()

	updater.release <- struct{}{}
	require.True(t, <-oldSent)
	require.Equal(t, "buffered", <-updater.entered)
	updater.release <- struct{}{}
	require.True(t, <-newSent)
	require.Equal(t, "target", <-updater.entered)
	updater.release <- struct{}{}
	require.Eventually(t, func() bool { return scheduler.InFlight() == 0 }, time.Second, time.Millisecond)
	assert.Equal(t, []string{"running", "buffered", "target"}, updater.order)
}

func TestRetirementCommitExcludesQueuedStartAndEnqueue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updater := &schedulerTestUpdater{entered: make(chan string, 2)}
	scheduler := NewScheduler(updater, 1, 1)
	require.True(t, scheduler.Enqueue(&feed.Config{ID: "target"}))
	committing := make(chan struct{})
	commit := make(chan struct{})
	retired := make(chan bool, 1)
	go func() {
		active, err := scheduler.RetireAfter("target", func() error {
			close(committing)
			<-commit
			return nil
		}, nil)
		retired <- err == nil && !active
	}()
	<-committing
	scheduler.Start(ctx)
	t.Cleanup(scheduler.Stop)
	enqueued := make(chan bool, 1)
	go func() { enqueued <- scheduler.Enqueue(&feed.Config{ID: "target"}) }()
	close(commit)
	require.True(t, <-retired)
	require.False(t, <-enqueued)
	select {
	case <-updater.entered:
		t.Fatal("a retired feed started during the state commit")
	case <-time.After(20 * time.Millisecond):
	}
	scheduler.Restore("target")
	require.True(t, scheduler.Enqueue(&feed.Config{ID: "target"}))
	select {
	case id := <-updater.entered:
		require.Equal(t, "target", id)
	case <-time.After(time.Second):
		t.Fatal("restored feed did not start")
	}
}

func TestRetireRestoreRejectsInitialEnqueueFromOldLifecycle(t *testing.T) {
	scheduler := NewScheduler(&schedulerTestUpdater{entered: make(chan string, 1)}, 1, 1)
	config := &feed.Config{ID: "target"}
	sequence := scheduler.LifecycleSequence(config.ID)
	active, err := scheduler.RetireAfter(config.ID, nil, nil)
	require.NoError(t, err)
	require.False(t, active)
	scheduler.Restore(config.ID)
	require.False(t, scheduler.EnqueueIfLifecycleSequence(config, nil, sequence))
	require.Zero(t, scheduler.QueueDepth())
}

func TestUncertainRetirementKeepsGateClosed(t *testing.T) {
	scheduler := NewScheduler(&schedulerTestUpdater{entered: make(chan string, 1)}, 1, 1)
	active, err := scheduler.RetireAfter("target", func() error { return ErrRetirementUncertain }, nil)
	require.ErrorIs(t, err, ErrRetirementUncertain)
	require.False(t, active)
	require.True(t, scheduler.Blocked("target"))
	require.False(t, scheduler.Enqueue(&feed.Config{ID: "target"}))
}

func TestSchedulerAppliesProviderScopedLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	updater := &schedulerTestUpdater{entered: make(chan string, 4), release: make(chan struct{})}
	scheduler := NewScheduler(updater, 2, 4)
	scheduler.Start(ctx)
	t.Cleanup(scheduler.Stop)

	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-a", URL: "https://rumble.com/c/A"}))
	require.True(t, scheduler.Enqueue(&feed.Config{ID: "feed-b", URL: "https://rumble.com/c/B"}))

	first := <-updater.entered
	assert.Contains(t, []string{"feed-a", "feed-b"}, first)

	select {
	case <-updater.entered:
		t.Fatal("second rumble feed should wait for provider slot")
	case <-time.After(30 * time.Millisecond):
	}

	updater.release <- struct{}{}
	second := <-updater.entered
	assert.Contains(t, []string{"feed-a", "feed-b"}, second)
	updater.release <- struct{}{}
	assert.LessOrEqual(t, updater.maxTotal, 1)
	for _, executionID := range updater.execIDs {
		assert.NotEmpty(t, executionID)
	}
}

// watchUpdater blocks each update until released and returns the error set for its feed.
type watchUpdater struct {
	entered chan string
	release chan struct{}
	errs    map[string]error
}

func (u *watchUpdater) Update(_ context.Context, cfg *feed.Config) error {
	u.entered <- cfg.ID
	<-u.release
	return u.errs[cfg.ID]
}

// recordingWatcher records what it hears, in order.
type recordingWatcher struct {
	mu     sync.Mutex
	events []string
	done   chan struct{}
}

func newRecordingWatcher() *recordingWatcher { return &recordingWatcher{done: make(chan struct{})} }

func (w *recordingWatcher) RunStarted() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, "started")
}

func (w *recordingWatcher) RunFinished(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.events = append(w.events, "failed: "+err.Error())
	} else {
		w.events = append(w.events, "finished")
	}
	close(w.done)
}

func (w *recordingWatcher) heard() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.events...)
}

func (w *recordingWatcher) wait(t *testing.T) []string {
	t.Helper()
	select {
	case <-w.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watcher never heard the update finish")
	}
	return w.heard()
}

func TestSchedulerWatchersFollowTheUpdate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	updater := &watchUpdater{entered: make(chan string), release: make(chan struct{}), errs: map[string]error{"bad": assert.AnError}}
	s := NewScheduler(updater, 1, 4)
	s.Start(ctx)
	defer func() {
		cancel()
		s.Stop()
	}()

	first := newRecordingWatcher()
	require.True(t, s.EnqueueWatched(&feed.Config{ID: "show"}, first))
	assert.Equal(t, "show", <-updater.entered)
	assert.Equal(t, []string{"started"}, first.heard())

	joined := newRecordingWatcher()
	assert.False(t, s.EnqueueWatched(&feed.Config{ID: "show"}, joined), "a running feed is not queued again")
	assert.Equal(t, []string{"started"}, joined.heard(), "a watcher that joins a running update hears it has started")

	queuedBad := newRecordingWatcher()
	require.True(t, s.EnqueueWatched(&feed.Config{ID: "bad"}, queuedBad))
	joinedBad := newRecordingWatcher()
	assert.False(t, s.EnqueueWatched(&feed.Config{ID: "bad"}, joinedBad), "a queued feed is not queued again")
	assert.Empty(t, joinedBad.heard(), "a queued update has not started")

	updater.release <- struct{}{}
	assert.Equal(t, []string{"started", "finished"}, first.wait(t))
	assert.Equal(t, []string{"started", "finished"}, joined.wait(t))

	assert.Equal(t, "bad", <-updater.entered)
	updater.release <- struct{}{}
	want := []string{"started", "failed: " + assert.AnError.Error()}
	assert.Equal(t, want, queuedBad.wait(t))
	assert.Equal(t, want, joinedBad.wait(t))
}

func TestSchedulerStopFinishesWatchersOfUpdatesThatNeverRan(t *testing.T) {
	// No workers run, so the update stays queued until Stop.
	s := NewScheduler(&watchUpdater{}, 1, 4)
	waiting := newRecordingWatcher()
	require.True(t, s.EnqueueWatched(&feed.Config{ID: "b"}, waiting))
	s.Stop()
	assert.Equal(t, []string{"failed: " + ErrStopping.Error()}, waiting.wait(t))

	late := newRecordingWatcher()
	assert.False(t, s.EnqueueWatched(&feed.Config{ID: "c"}, late))
	assert.Equal(t, []string{"failed: " + ErrStopping.Error()}, late.wait(t), "a stopping scheduler refuses and says why")
}

func TestRestoreGateHoldsQueuedWorkAndRefusesNewUpdates(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gate := restoregate.New()
	updater := &schedulerTestUpdater{entered: make(chan string, 4)}
	scheduler := NewScheduler(updater, 1, 4)
	scheduler.SetRestoreGate(gate)
	require.True(t, scheduler.Enqueue(&feed.Config{ID: "held"}), "queued before the gate activates")

	gate.Enter()
	scheduler.Start(ctx)
	t.Cleanup(scheduler.Stop)
	select {
	case id := <-updater.entered:
		t.Fatalf("queued update %q started while the restore gate was held", id)
	case <-time.After(50 * time.Millisecond):
	}
	require.True(t, scheduler.RestorePaused())

	refused := newRecordingWatcher()
	require.False(t, scheduler.EnqueueWatched(&feed.Config{ID: "new"}, refused))
	assert.Equal(t, []string{"failed: " + ErrRestorePaused.Error()}, refused.heard())
	assert.Equal(t, 1, scheduler.QueueDepth(), "only the held update is queued")

	gate.Leave()
	select {
	case id := <-updater.entered:
		assert.Equal(t, "held", id, "queued work resumes after the restore gate releases")
	case <-time.After(time.Second):
		t.Fatal("held update did not resume after the gate released")
	}
	require.Eventually(t, func() bool { return scheduler.InFlight() == 0 }, time.Second, 5*time.Millisecond)
	assert.False(t, scheduler.RestorePaused())

	resumed := newRecordingWatcher()
	require.True(t, scheduler.EnqueueWatched(&feed.Config{ID: "new"}, resumed))
	select {
	case id := <-updater.entered:
		assert.Equal(t, "new", id)
	case <-time.After(time.Second):
		t.Fatal("new update did not start after the gate released")
	}
	require.Eventually(t, func() bool { return scheduler.InFlight() == 0 }, time.Second, 5*time.Millisecond)
}
