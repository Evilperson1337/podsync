package update

import (
	"context"
	"errors"
	"expvar"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mxpv/podsync/pkg/builder"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/restoregate"
	log "github.com/sirupsen/logrus"
)

var (
	// ErrRetirementUncertain keeps the feed gated when the durable write cannot be resolved.
	ErrRetirementUncertain = errors.New("feed retirement outcome uncertain")
	metricQueueDepth       = expvar.NewInt("update_queue_depth")
	metricActiveFeeds      = expvar.NewInt("update_active_feeds")
	metricEnqueueRequests  = expvar.NewInt("update_enqueue_requests_total")
	metricEnqueueDropped   = expvar.NewInt("update_enqueue_deduplicated_total")
	metricRunsStarted      = expvar.NewInt("update_runs_started_total")
	metricRunsFinished     = expvar.NewInt("update_runs_finished_total")
	metricRunsFailed       = expvar.NewInt("update_runs_failed_total")
	metricProviderBlocked  = expvar.NewInt("update_provider_limit_waits_total")
)

// FeedUpdater performs a single feed's update; Manager implements it. Scheduler depends on this
// interface rather than *Manager directly so tests can substitute a fake updater.
type FeedUpdater interface {
	Update(ctx context.Context, feedConfig *feed.Config) error
}

// RunWatcher hears how one feed update goes: RunStarted when a worker begins it, then RunFinished
// with the update's error. The scheduler calls both while holding its lock, so a watcher must be
// quick and must not call the Scheduler.
type RunWatcher interface {
	RunStarted()
	RunFinished(err error)
}

// ErrStopping finishes the watchers of updates that will not run because the scheduler stopped.
var ErrStopping = errors.New("podsync is shutting down, so the update did not run")

// ErrRetired finishes a queued run that was cancelled when its feed was retired.
var ErrRetired = errors.New("feed was retired before its update started")

// ErrRestorePaused finishes a queued run or new update refused while a restore gate is active.
var ErrRestorePaused = errors.New("feed updates are paused while a restore runs")

type queuedFeed struct {
	config   *feed.Config
	sequence uint64
}

// Scheduler runs feed updates on a fixed pool of worker goroutines, fed by a bounded queue.
// Enqueue is deduplicated: a feed already queued or already running is skipped rather than queued
// twice. Some providers additionally get their own concurrency cap (see providerSem) independent
// of the worker pool size. A Scheduler must be created with NewScheduler.
type Scheduler struct {
	updater FeedUpdater
	workers int

	queue chan queuedFeed

	mu            sync.Mutex
	enqueued      map[string]*feed.Config
	queuedSeq     map[string]uint64
	nextSeq       uint64
	inFlight      map[string]struct{}
	blocked       map[string]bool
	lifecycleSeq  map[string]uint64
	idleCallbacks map[string][]func()
	watchers      map[string][]RunWatcher // by feed ID: who hears about its queued or running update
	stopping      bool
	activeRuns    int32
	wg            sync.WaitGroup
	providerSem   map[model.Provider]chan struct{}
	restoreGate   *restoregate.Gate
}

// SetRestoreGate installs the gate that pauses starts and refuses new work during a restore.
func (s *Scheduler) SetRestoreGate(gate *restoregate.Gate) {
	s.mu.Lock()
	s.restoreGate = gate
	s.mu.Unlock()
}

func (s *Scheduler) restorePaused() bool {
	return s.restoreGate != nil && s.restoreGate.Active()
}

// RestorePaused reports whether a restore window is holding the scheduler.
func (s *Scheduler) RestorePaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restorePaused()
}

func (s *Scheduler) waitForRestore(ctx context.Context) error {
	s.mu.Lock()
	gate := s.restoreGate
	s.mu.Unlock()
	return gate.Wait(ctx)
}

// NewScheduler builds a Scheduler that dispatches updates to updater across workers goroutines,
// buffering up to queueSize pending feeds before Enqueue starts blocking. workers below 1 and
// queueSize below workers are both raised to a workable minimum. Call Start to begin processing.
func NewScheduler(updater FeedUpdater, workers int, queueSize int) *Scheduler {
	if workers < 1 {
		workers = 1
	}
	if queueSize < workers {
		queueSize = workers
	}
	s := &Scheduler{
		updater:       updater,
		workers:       workers,
		queue:         make(chan queuedFeed, queueSize),
		enqueued:      map[string]*feed.Config{},
		queuedSeq:     map[string]uint64{},
		inFlight:      map[string]struct{}{},
		blocked:       map[string]bool{},
		lifecycleSeq:  map[string]uint64{},
		idleCallbacks: map[string][]func(){},
		watchers:      map[string][]RunWatcher{},
		providerSem: map[model.Provider]chan struct{}{
			model.ProviderRumble: make(chan struct{}, 1),
		},
	}
	log.WithFields(log.Fields{"scheduler_ptr": fmt.Sprintf("%p", s), "workers": workers, "queue_size": queueSize, "stopping": s.stopping}).Info("scheduler created")
	return s
}

// Start launches the worker goroutines; it returns immediately. The workers run until ctx is
// canceled or Stop is called (see Stop for why callers must do the former before the latter).
func (s *Scheduler) Start(ctx context.Context) {
	log.WithFields(log.Fields{"scheduler_ptr": fmt.Sprintf("%p", s), "stopping": s.stopping}).Info("scheduler starting workers")
	for i := 0; i < s.workers; i++ {
		s.wg.Add(1)
		go s.worker(ctx, i+1)
	}
}

// Stop marks the scheduler as no longer accepting new work and blocks until every worker started
// by Start has returned. The context passed to Start must already be canceled (or about to be)
// before calling Stop, since that cancellation is what makes idle workers exit; Stop itself does
// not stop them.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if !s.stopping {
		log.WithFields(log.Fields{"scheduler_ptr": fmt.Sprintf("%p", s)}).Info("scheduler stop requested")
		log.Debug(string(debug.Stack()))
		s.stopping = true
	}
	s.mu.Unlock()
	// Workers exit via ctx.Done() (set up in Start), not by s.queue being closed: every caller
	// cancels that context before calling Stop, and closing s.queue here as well would race with
	// the unlocked send in Enqueue below.
	s.wg.Wait()

	// Updates still queued will never run: tell whoever is waiting for them.
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, watchers := range s.watchers {
		for _, w := range watchers {
			w.RunFinished(ErrStopping)
		}
		delete(s.watchers, id)
	}
}

// Enqueue schedules cfg for update, returning false without queueing it if cfg is nil, the
// scheduler is stopping, or the feed is already queued or currently running. It blocks only when
// the queue is at capacity and every worker is busy (ordinary backpressure); it never blocks
// indefinitely.
func (s *Scheduler) Enqueue(cfg *feed.Config) bool {
	return s.EnqueueWatched(cfg, nil)
}

// EnqueueWatched is Enqueue with a watcher for the update. When the feed is already queued or
// running, w follows that update instead, and hears RunStarted at once if it is running. When the
// scheduler is stopping, w hears RunFinished(ErrStopping) at once. Either way w hears RunFinished
// exactly once. w may be nil.
func (s *Scheduler) EnqueueWatched(cfg *feed.Config, w RunWatcher) bool {
	return s.enqueueWatched(cfg, w, nil)
}

// LifecycleSequence identifies the current retirement/restore generation.
func (s *Scheduler) LifecycleSequence(id string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lifecycleSeq[id]
}

// EnqueueIfLifecycleSequence queues cfg only while the feed is still in the lifecycle generation
// sequence was read in. A retirement or restore since then refuses it, and w hears
// RunFinished(ErrRetired), so an operation following the update never stays queued.
func (s *Scheduler) EnqueueIfLifecycleSequence(cfg *feed.Config, w RunWatcher, sequence uint64) bool {
	return s.enqueueWatched(cfg, w, &sequence)
}

func (s *Scheduler) enqueueWatched(cfg *feed.Config, w RunWatcher, expectedSequence *uint64) bool {
	if cfg == nil {
		log.Info("skipping update enqueue because feed config is nil")
		return false
	}
	metricEnqueueRequests.Add(1)

	s.mu.Lock()
	if expectedSequence != nil && s.lifecycleSeq[cfg.ID] != *expectedSequence {
		if w != nil {
			w.RunFinished(ErrRetired)
		}
		s.mu.Unlock()
		return false
	}

	if s.stopping {
		log.WithFields(log.Fields{"feed_id": cfg.ID, "scheduler_ptr": fmt.Sprintf("%p", s)}).Info("skipping update enqueue because scheduler is stopping")
		if w != nil {
			w.RunFinished(ErrStopping)
		}
		s.mu.Unlock()
		return false
	}
	if s.restorePaused() {
		log.WithFields(log.Fields{"feed_id": cfg.ID, "scheduler_ptr": fmt.Sprintf("%p", s)}).Info("skipping update enqueue because a restore is in progress")
		if w != nil {
			w.RunFinished(ErrRestorePaused)
		}
		s.mu.Unlock()
		return false
	}
	if s.blocked[cfg.ID] {
		if w != nil {
			w.RunFinished(ErrRetired)
		}
		s.mu.Unlock()
		return false
	}
	if _, ok := s.inFlight[cfg.ID]; ok {
		metricEnqueueDropped.Add(1)
		log.WithField("feed_id", cfg.ID).Info("skipping update enqueue because feed is already running")
		if w != nil {
			s.watchers[cfg.ID] = append(s.watchers[cfg.ID], w)
			w.RunStarted()
		}
		s.mu.Unlock()
		return false
	}
	if _, ok := s.enqueued[cfg.ID]; ok {
		metricEnqueueDropped.Add(1)
		log.WithField("feed_id", cfg.ID).Info("skipping update enqueue because feed is already queued")
		if w != nil {
			s.watchers[cfg.ID] = append(s.watchers[cfg.ID], w)
		}
		s.mu.Unlock()
		return false
	}

	s.enqueued[cfg.ID] = cfg
	s.nextSeq++
	sequence := s.nextSeq
	s.queuedSeq[cfg.ID] = sequence
	if w != nil {
		s.watchers[cfg.ID] = []RunWatcher{w}
	}
	metricQueueDepth.Set(int64(len(s.enqueued)))
	log.WithFields(log.Fields{
		"feed_id":     cfg.ID,
		"queue_depth": len(s.enqueued),
	}).Info("feed update enqueued")
	s.mu.Unlock()

	// Sent outside the lock: s.queue can be full (a real backpressure wait, not a bug) while every
	// worker is mid-update, and workers need s.mu themselves (via startFeed/finishFeed) to make
	// progress. Holding s.mu across this send would deadlock that case, since no worker could ever
	// record completion and loop back to drain the queue.
	s.queue <- queuedFeed{config: cfg, sequence: sequence}
	return true
}

// RetireAfter commits the durable state while the scheduler lock excludes a new
// start or enqueue, then blocks the feed and invalidates queued work. A failed
// commit leaves the gate and queue unchanged. persist must not call the Scheduler.
func (s *Scheduler) RetireAfter(id string, persist func() error, afterActive func()) (bool, error) {
	s.mu.Lock()
	var persistErr error
	if persist != nil {
		persistErr = persist()
		if persistErr != nil && !errors.Is(persistErr, ErrRetirementUncertain) {
			s.mu.Unlock()
			return false, persistErr
		}
	}
	s.blocked[id] = true
	s.lifecycleSeq[id]++
	if _, queued := s.enqueued[id]; queued {
		delete(s.enqueued, id)
		delete(s.queuedSeq, id)
		metricQueueDepth.Set(int64(len(s.enqueued)))
		for _, watcher := range s.watchers[id] {
			watcher.RunFinished(ErrRetired)
		}
		delete(s.watchers, id)
	}
	_, active := s.inFlight[id]
	if active && afterActive != nil {
		s.idleCallbacks[id] = append(s.idleCallbacks[id], afterActive)
	}
	s.mu.Unlock()
	return active, persistErr
}

// Retire blocks a feed without a persistent state change. Startup uses it for
// feeds already retired in the management store.
func (s *Scheduler) Retire(id string, afterActive func()) bool {
	active, _ := s.RetireAfter(id, nil, afterActive)
	return active
}

// Restore allows later enqueue requests. Invalidated queue items remain invalid.
func (s *Scheduler) Restore(id string) {
	s.mu.Lock()
	delete(s.blocked, id)
	s.lifecycleSeq[id]++
	s.mu.Unlock()
}

func (s *Scheduler) Blocked(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blocked[id]
}

func (s *Scheduler) InFlightFeed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, active := s.inFlight[id]
	return active
}

func (s *Scheduler) worker(ctx context.Context, workerID int) {
	defer s.wg.Done()
	for {
		if err := s.waitForRestore(ctx); err != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case item := <-s.queue:
			cfg := item.config
			if cfg == nil {
				continue
			}
			if !s.startWhenResumed(ctx, item) {
				continue
			}
			started := time.Now()
			runCtx, executionID := withExecutionID(ctx, cfg.ID)
			releaseProvider := s.acquireProviderSlot(cfg, executionID)
			metricRunsStarted.Add(1)
			metricActiveFeeds.Set(int64(atomic.AddInt32(&s.activeRuns, 1)))
			logger := log.WithFields(log.Fields{
				"feed_id":      cfg.ID,
				"worker_id":    workerID,
				"queue_depth":  s.QueueDepth(),
				"active_feeds": atomic.LoadInt32(&s.activeRuns),
				"execution_id": executionID,
			})
			logger.Info("feed update started")
			err := s.updater.Update(runCtx, cfg)
			duration := time.Since(started)
			if err != nil {
				metricRunsFailed.Add(1)
				logger.WithError(err).WithField("duration", duration).Error("feed update failed")
			} else {
				logger.WithField("duration", duration).Info("feed update finished")
			}
			metricRunsFinished.Add(1)
			metricActiveFeeds.Set(int64(atomic.AddInt32(&s.activeRuns, -1)))
			if releaseProvider != nil {
				releaseProvider()
			}
			s.finishFeed(cfg, err)
		}
	}
}

func (s *Scheduler) acquireProviderSlot(cfg *feed.Config, executionID string) func() {
	provider, ok := s.providerForFeed(cfg)
	if !ok {
		return nil
	}
	sem, ok := s.providerSem[provider]
	if !ok {
		return nil
	}
	if len(sem) == cap(sem) {
		metricProviderBlocked.Add(1)
		log.WithFields(log.Fields{"feed_id": cfg.ID, "provider": provider, "execution_id": executionID}).Info("waiting for provider execution slot")
	}
	sem <- struct{}{}
	log.WithFields(log.Fields{"feed_id": cfg.ID, "provider": provider, "execution_id": executionID}).Debug("provider execution slot acquired")
	return func() {
		<-sem
		log.WithFields(log.Fields{"feed_id": cfg.ID, "provider": provider, "execution_id": executionID}).Debug("provider execution slot released")
	}
}

func (s *Scheduler) providerForFeed(cfg *feed.Config) (model.Provider, bool) {
	if cfg == nil || cfg.URL == "" {
		return "", false
	}
	info, err := builder.ParseURL(cfg.URL)
	if err != nil {
		return "", false
	}
	return info.Provider, true
}

// startWhenResumed holds a dequeued item until a restore gate releases. The item stays in
// enqueued, so deduplication and queue depth stay correct while it waits, and a retirement or
// restore during the wait still invalidates it.
func (s *Scheduler) startWhenResumed(ctx context.Context, item queuedFeed) bool {
	for {
		if err := s.waitForRestore(ctx); err != nil {
			return false
		}
		started, retry := s.startFeedOrPaused(item)
		if started {
			return true
		}
		if !retry {
			return false
		}
	}
}

func (s *Scheduler) startFeedOrPaused(item queuedFeed) (started, retry bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := item.config
	if s.blocked[cfg.ID] || s.queuedSeq[cfg.ID] != item.sequence {
		return false, false
	}
	if s.restorePaused() {
		return false, true
	}
	delete(s.enqueued, cfg.ID)
	delete(s.queuedSeq, cfg.ID)
	s.inFlight[cfg.ID] = struct{}{}
	metricQueueDepth.Set(int64(len(s.enqueued)))
	for _, w := range s.watchers[cfg.ID] {
		w.RunStarted()
	}
	return true, false
}

func (s *Scheduler) finishFeed(cfg *feed.Config, err error) {
	s.mu.Lock()
	delete(s.inFlight, cfg.ID)
	metricQueueDepth.Set(int64(len(s.enqueued)))
	for _, w := range s.watchers[cfg.ID] {
		w.RunFinished(err)
	}
	delete(s.watchers, cfg.ID)
	callbacks := s.idleCallbacks[cfg.ID]
	delete(s.idleCallbacks, cfg.ID)
	s.mu.Unlock()
	for _, callback := range callbacks {
		callback()
	}
}

// QueueDepth returns the number of feeds currently waiting to start.
func (s *Scheduler) QueueDepth() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.enqueued)
}

// InFlight returns the number of feeds currently being updated.
func (s *Scheduler) InFlight() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.inFlight)
}

// Stats returns a short human-readable summary of QueueDepth and InFlight, for logging.
func (s *Scheduler) Stats() string {
	return fmt.Sprintf("queued=%d in_flight=%d", s.QueueDepth(), s.InFlight())
}
