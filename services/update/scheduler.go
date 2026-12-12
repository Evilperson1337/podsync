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
	log "github.com/sirupsen/logrus"
)

var (
	metricQueueDepth      = expvar.NewInt("update_queue_depth")
	metricActiveFeeds     = expvar.NewInt("update_active_feeds")
	metricEnqueueRequests = expvar.NewInt("update_enqueue_requests_total")
	metricEnqueueDropped  = expvar.NewInt("update_enqueue_deduplicated_total")
	metricRunsStarted     = expvar.NewInt("update_runs_started_total")
	metricRunsFinished    = expvar.NewInt("update_runs_finished_total")
	metricRunsFailed      = expvar.NewInt("update_runs_failed_total")
	metricProviderBlocked = expvar.NewInt("update_provider_limit_waits_total")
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

// Scheduler runs feed updates on a fixed pool of worker goroutines, fed by a bounded queue.
// Enqueue is deduplicated: a feed already queued or already running is skipped rather than queued
// twice. Some providers additionally get their own concurrency cap (see providerSem) independent
// of the worker pool size. A Scheduler must be created with NewScheduler.
type Scheduler struct {
	updater FeedUpdater
	workers int

	queue chan *feed.Config

	mu          sync.Mutex
	enqueued    map[string]*feed.Config
	inFlight    map[string]struct{}
	watchers    map[string][]RunWatcher // by feed ID: who hears about its queued or running update
	stopping    bool
	activeRuns  int32
	wg          sync.WaitGroup
	providerSem map[model.Provider]chan struct{}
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
		updater:  updater,
		workers:  workers,
		queue:    make(chan *feed.Config, queueSize),
		enqueued: map[string]*feed.Config{},
		inFlight: map[string]struct{}{},
		watchers: map[string][]RunWatcher{},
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
	if cfg == nil {
		log.Info("skipping update enqueue because feed config is nil")
		return false
	}
	metricEnqueueRequests.Add(1)

	s.mu.Lock()

	if s.stopping {
		log.WithFields(log.Fields{"feed_id": cfg.ID, "scheduler_ptr": fmt.Sprintf("%p", s)}).Info("skipping update enqueue because scheduler is stopping")
		if w != nil {
			w.RunFinished(ErrStopping)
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
	s.queue <- cfg
	return true
}

func (s *Scheduler) worker(ctx context.Context, workerID int) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case cfg := <-s.queue:
			if cfg == nil {
				continue
			}
			s.startFeed(cfg)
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

func (s *Scheduler) startFeed(cfg *feed.Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.enqueued, cfg.ID)
	s.inFlight[cfg.ID] = struct{}{}
	metricQueueDepth.Set(int64(len(s.enqueued)))
	for _, w := range s.watchers[cfg.ID] {
		w.RunStarted()
	}
}

func (s *Scheduler) finishFeed(cfg *feed.Config, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.inFlight, cfg.ID)
	metricQueueDepth.Set(int64(len(s.enqueued)))
	for _, w := range s.watchers[cfg.ID] {
		w.RunFinished(err)
	}
	delete(s.watchers, cfg.ID)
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
