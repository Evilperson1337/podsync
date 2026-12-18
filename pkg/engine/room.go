// Package engine is the Engine Room: the downloader binaries Podsync keeps, which one runs, and
// self-update. Up to Keep downloaded versions stay on disk beside the deployment's own binary, so
// a bad release can be rolled back. A pin holds one binary: it is never pruned and self-update
// never replaces it. Self-update is off unless downloader.self_update is set, and while it is off
// nothing is fetched. Every change is recorded in the management store's history.
//
// See docs/wayfinder/tickets/0017-phase-6-decisions.md and docs/admin.md.
package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// UpdatePeriod is how often self-update checks for a new release.
const UpdatePeriod = 24 * time.Hour

var (
	// ErrDisabled means self-update is off, so nothing was fetched.
	ErrDisabled = errors.New("self-update is off; an administrator turns it on with downloader.self_update")
	// ErrUnknownVersion means the version is not one the Engine Room keeps.
	ErrUnknownVersion = errors.New("the Engine Room does not keep that downloader version")
	// ErrMissingBinary means a kept version's binary is no longer on disk.
	ErrMissingBinary = errors.New("that downloader version's binary is missing from disk")
	// ErrCustomBinary means the deployment names its own binary, which always runs.
	ErrCustomBinary = errors.New("downloader.custom_binary is set by the deployment, so it always runs; versions cannot be changed here")
)

// PinnedError refuses a change because another binary is pinned.
type PinnedError struct{ Pinned string }

func (e *PinnedError) Error() string {
	return fmt.Sprintf("downloader version %s is pinned; unpin it first", e.Pinned)
}

// Store is the part of the management store the Engine Room uses.
type Store interface {
	EngineState(context.Context) (mgmtstore.EngineState, error)
	ApplyEngineChange(context.Context, mgmtstore.EngineChange) error
	EngineHistory(context.Context, int) ([]mgmtstore.EngineEvent, error)
}

// Options configure a Room.
type Options struct {
	Store Store
	// Dir holds the kept binaries, one directory per version. The Room owns it: anything else
	// found there is removed when the Room opens.
	Dir string
	// System is the deployment's own binary: downloader.custom_binary, or yt-dlp on PATH.
	System string
	// Custom says System came from downloader.custom_binary. It always runs, self-update is off,
	// and rollback and pin are refused.
	Custom bool
	// SelfUpdate is downloader.self_update. Off by default.
	SelfUpdate bool
	// Source is where self-update fetches releases.
	Source Source
	// Use receives the path of the binary to run, at Open and whenever it changes.
	Use func(path string)
	Now func() time.Time
}

// Room manages the kept downloader binaries. Its methods are safe for concurrent use: changes
// are serialized, and a self-update downloads without holding the lock, then re-reads the state
// before it installs, so a pin or rollback made meanwhile wins.
type Room struct {
	opts Options
	mu   sync.Mutex // serializes read, plan, write and Use
}

// Version is one binary as the Engine Room shows it.
type Version struct {
	ID          string     `json:"id"`
	SHA256      string     `json:"sha256,omitempty"`
	InstalledAt *time.Time `json:"installed_at,omitempty"`
	Active      bool       `json:"active"`
	Pinned      bool       `json:"pinned"`
	Available   bool       `json:"available"` // the binary is on disk
	System      bool       `json:"system"`
}

// Event is one recorded change.
type Event struct {
	Action     string    `json:"action"`
	Version    string    `json:"version"`
	Previous   string    `json:"previous,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	Actor      string    `json:"actor,omitempty"`
	RecordedAt time.Time `json:"recorded_at"`
}

// Snapshot is the Engine Room at one moment.
type Snapshot struct {
	SelfUpdate   bool      `json:"self_update"`
	CustomBinary bool      `json:"custom_binary"`
	Keep         int       `json:"keep"`
	Running      string    `json:"running"` // the binary in use: a version ID or mgmtstore.EngineSystem
	Versions     []Version `json:"versions"`
	History      []Event   `json:"history"`
}

// Open prepares the directory, removes what an interrupted update or an old prune left, and
// hands the binary to run to opts.Use.
func Open(ctx context.Context, opts Options) (*Room, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Custom {
		opts.SelfUpdate = false
	}
	if err := os.MkdirAll(opts.Dir, 0o700); err != nil {
		return nil, errors.Wrap(err, "create the Engine Room directory")
	}
	r := &Room{opts: opts}
	r.mu.Lock()
	defer r.mu.Unlock()
	state, err := opts.Store.EngineState(ctx)
	if err != nil {
		return nil, err
	}
	r.removeStray(state)
	r.use(state)
	return r, nil
}

// removeStray deletes entries of the directory that are not kept versions.
func (r *Room) removeStray(state mgmtstore.EngineState) {
	entries, err := os.ReadDir(r.opts.Dir)
	if err != nil {
		log.WithError(err).Warn("engine: could not list the Engine Room directory")
		return
	}
	for _, entry := range entries {
		if kept(state, entry.Name()) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(r.opts.Dir, entry.Name())); err != nil {
			log.WithError(err).WithField("entry", entry.Name()).Warn("engine: could not remove a stray file")
		}
	}
}

// running is the binary that runs for state: the active version, unless the deployment names
// a custom binary or the active version's binary is gone.
func (r *Room) running(state mgmtstore.EngineState) string {
	if r.opts.Custom || state.Active == mgmtstore.EngineSystem || !r.available(state.Active) {
		return mgmtstore.EngineSystem
	}
	return state.Active
}

func (r *Room) use(state mgmtstore.EngineState) {
	running := r.running(state)
	if running != state.Active && !r.opts.Custom {
		log.WithField("version", state.Active).Warn("engine: the active downloader binary is missing; running the deployment's binary")
	}
	path := r.opts.System
	if running != mgmtstore.EngineSystem {
		path = r.binary(running)
	}
	if r.opts.Use != nil {
		r.opts.Use(path)
	}
}

func (r *Room) binary(id string) string {
	return filepath.Join(r.opts.Dir, id, binaryName())
}

func (r *Room) available(id string) bool {
	if id == mgmtstore.EngineSystem {
		return true
	}
	info, err := os.Stat(r.binary(id))
	return err == nil && info.Mode().IsRegular()
}

// Snapshot reads the Engine Room for display.
func (r *Room) Snapshot(ctx context.Context) (Snapshot, error) {
	r.mu.Lock()
	state, err := r.opts.Store.EngineState(ctx)
	r.mu.Unlock()
	if err != nil {
		return Snapshot{}, err
	}
	events, err := r.opts.Store.EngineHistory(ctx, 50)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{SelfUpdate: r.opts.SelfUpdate, CustomBinary: r.opts.Custom, Keep: Keep, Running: r.running(state), Versions: []Version{}, History: []Event{}}
	for _, v := range state.Versions {
		installed := v.InstalledAt
		snapshot.Versions = append(snapshot.Versions, Version{ID: v.ID, SHA256: v.SHA256, InstalledAt: &installed,
			Active: v.ID == state.Active, Pinned: state.Pinned && v.ID == state.Active, Available: r.available(v.ID)})
	}
	snapshot.Versions = append(snapshot.Versions, Version{ID: mgmtstore.EngineSystem, System: true, Available: true,
		Active: state.Active == mgmtstore.EngineSystem, Pinned: state.Pinned && state.Active == mgmtstore.EngineSystem})
	for _, e := range events {
		snapshot.History = append(snapshot.History, Event{Action: e.Action, Version: e.Version, Previous: e.Previous, Detail: e.Detail, Actor: e.Actor, RecordedAt: e.RecordedAt})
	}
	return snapshot, nil
}

// Rollback makes a kept version, or mgmtstore.EngineSystem, the binary that runs.
func (r *Room) Rollback(ctx context.Context, target, actor string) error {
	return r.change(ctx, target, func(state mgmtstore.EngineState) (mgmtstore.EngineChange, bool, error) {
		return planRollback(state, target, actor)
	})
}

// Pin makes target run and holds it there.
func (r *Room) Pin(ctx context.Context, target, actor string) error {
	return r.change(ctx, target, func(state mgmtstore.EngineState) (mgmtstore.EngineChange, bool, error) {
		return planPin(state, target, actor)
	})
}

// Unpin releases the pin. The pinned binary keeps running.
func (r *Room) Unpin(ctx context.Context, actor string) error {
	return r.change(ctx, mgmtstore.EngineSystem, func(state mgmtstore.EngineState) (mgmtstore.EngineChange, bool, error) {
		change, changed := planUnpin(state, actor)
		return change, changed, nil
	})
}

// change applies an administrator's change to target under the lock.
func (r *Room) change(ctx context.Context, target string, plan func(mgmtstore.EngineState) (mgmtstore.EngineChange, bool, error)) error {
	if r.opts.Custom {
		return ErrCustomBinary
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	state, err := r.opts.Store.EngineState(ctx)
	if err != nil {
		return err
	}
	change, changed, err := plan(state)
	if err != nil || !changed {
		return err
	}
	if !r.available(target) {
		return ErrMissingBinary
	}
	if err := r.opts.Store.ApplyEngineChange(ctx, change); err != nil {
		return err
	}
	state.Active, state.Pinned = change.Active, change.Pinned
	r.use(state)
	return nil
}

// binaryName is the file name of a kept binary, as the release assets name it.
func binaryName() string {
	if runtime.GOOS == "windows" {
		return "yt-dlp.exe"
	}
	return "yt-dlp"
}
