// Package restoregate is the process-wide gate for a restore or restore rehearsal. While it is
// active, scheduled feed updates and downloads, hooks and webhook deliveries stay paused, and admin
// work that would download or update is refused. No work is dropped: schedules remain registered,
// existing queued items wait, and workers resume when the gate is released.
package restoregate

import (
	"context"
	"sync"
)

// Gate is a reference-counted pause for restore windows. A nil *Gate is an inactive gate, so
// components can take an optional gate without nil checks everywhere.
type Gate struct {
	mu     sync.Mutex
	active int
	done   chan struct{} // closed when active returns to zero; nil while inactive
}

// New returns an inactive gate.
func New() *Gate { return &Gate{} }

// Enter activates the gate, or increments its depth if already active.
func (g *Gate) Enter() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.active == 0 {
		g.done = make(chan struct{})
	}
	g.active++
	g.mu.Unlock()
}

// Leave releases one activation. When no activation remains, waiting workers resume.
func (g *Gate) Leave() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.active == 0 {
		g.mu.Unlock()
		return
	}
	g.active--
	if g.active == 0 {
		close(g.done)
		g.done = nil
	}
	g.mu.Unlock()
}

// Active reports whether a restore window currently holds the gate.
func (g *Gate) Active() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active > 0
}

// Wait blocks until the gate is inactive or ctx ends. A nil gate returns immediately.
func (g *Gate) Wait(ctx context.Context) error {
	if g == nil {
		return nil
	}
	for {
		g.mu.Lock()
		if g.active == 0 {
			g.mu.Unlock()
			return nil
		}
		done := g.done
		g.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
