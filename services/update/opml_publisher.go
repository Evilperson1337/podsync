package update

import (
	"context"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"
)

// OPMLBuildFunc (re)generates and publishes the OPML file. Manager.BuildOPMLNow is the production
// implementation; NewOPMLPublisher takes one as a dependency so tests can substitute a fake.
type OPMLBuildFunc func(ctx context.Context) error

// OPMLPublisher debounces OPML rebuild requests: multiple calls to Request within debounce of each
// other result in a single call to build. A nil *OPMLPublisher is valid and Request/Flush are
// no-ops on it, so callers that don't need OPML support can leave the field unset.
type OPMLPublisher struct {
	build    OPMLBuildFunc
	debounce time.Duration

	mu      sync.Mutex
	timer   *time.Timer
	pending bool
}

// NewOPMLPublisher builds an OPMLPublisher that calls build at most once per debounce interval.
// debounce values <= 0 are replaced with a default of one second.
func NewOPMLPublisher(build OPMLBuildFunc, debounce time.Duration) *OPMLPublisher {
	if debounce <= 0 {
		debounce = time.Second
	}
	return &OPMLPublisher{build: build, debounce: debounce}
}

// Request schedules a rebuild after the debounce interval, resetting the timer if one is already
// pending. It returns immediately; the rebuild itself runs asynchronously, and a build error is
// logged (there is no caller left to return it to by the time it happens).
func (p *OPMLPublisher) Request(_ context.Context) {
	if p == nil || p.build == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending = true
	if p.timer != nil {
		p.timer.Reset(p.debounce)
		return
	}
	p.timer = time.AfterFunc(p.debounce, func() {
		if err := p.flush(context.Background()); err != nil {
			log.WithError(err).Error("failed to build opml from debounced publisher request")
		}
	})
	log.WithField("debounce", p.debounce).Debug("opml rebuild requested")
}

// Flush builds immediately if a request is pending, canceling any scheduled debounce timer, and
// returns the build error to the caller. It is a no-op returning nil if nothing is pending.
func (p *OPMLPublisher) Flush(ctx context.Context) error {
	if p == nil || p.build == nil {
		return nil
	}
	return p.flush(ctx)
}

func (p *OPMLPublisher) flush(ctx context.Context) error {
	p.mu.Lock()
	if !p.pending {
		p.mu.Unlock()
		return nil
	}
	p.pending = false
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.mu.Unlock()

	log.Debug("building podcast OPML from publisher")
	return p.build(ctx)
}
