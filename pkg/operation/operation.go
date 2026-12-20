// Package operation tracks long-running work that an API request started and answered with 202
// Accepted: what it is, who asked for it, and how far it has got. Browsers poll it at
// /api/v1/operations/{id}. Decisions: docs/wayfinder/PLAN.md, phase 4, "Operation progress".
//
// The registry is in memory. A restart forgets every operation, and a browser that asks after one
// gets 404 and shows the outcome as unknown, never as success.
package operation

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/mxpv/podsync/pkg/authz"
)

// State is where an operation is in its life.
type State string

const (
	Queued    State = "queued"
	Running   State = "running"
	Succeeded State = "succeeded"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// transitions lists the states an operation may move to from each state. A state with no entry is
// terminal: its outcome is final. Running to running is how progress is reported.
var transitions = map[State][]State{
	Queued:  {Running, Failed, Cancelled},
	Running: {Running, Succeeded, Failed, Cancelled},
}

// Terminal reports whether s is a final state.
func (s State) Terminal() bool { return len(transitions[s]) == 0 }

func canMove(from, to State) bool {
	for _, next := range transitions[from] {
		if next == to {
			return true
		}
	}
	return false
}

// Kind names what an operation does.
type Kind string

const (
	// KindFeedUpdate is an update of one feed, started with POST /api/feeds/{id}/update or by the schedule.
	KindFeedUpdate Kind = "feed-update"
	// KindSignatureJob is a signature check, scan, apply or reprocess job.
	KindSignatureJob Kind = "signature-job"
)

// Operation is a snapshot of one operation, as the API returns it.
type Operation struct {
	ID    string `json:"id"`
	Kind  Kind   `json:"kind"`
	Label string `json:"label"`
	// FeedID is the feed the operation works on, when it works on one.
	FeedID string `json:"feed_id,omitempty"`
	// Owner is the user who started the operation, or OwnerSystem. Listeners see only their own (Visible).
	Owner string `json:"owner"`
	State State  `json:"state"`
	// Progress is the share done, from 0 to 1, or nil when it is not known.
	Progress *float64  `json:"progress"`
	Error    string    `json:"error,omitempty"`
	Created  time.Time `json:"created_at"`
	Updated  time.Time `json:"updated_at"`
}

// Spec describes a new operation.
type Spec struct {
	Kind   Kind
	Label  string
	FeedID string
	Owner  string
}

// OwnerSystem owns the operations Podsync starts itself, such as scheduled feed updates. The
// parentheses keep it out of the usernames the admin interface accepts.
const OwnerSystem = "(system)"

// Visible reports whether p may read op. It is the only visibility rule: administrators see every
// operation, listeners only their own, and anyone else none. Every read goes through it.
func Visible(p authz.Principal, op Operation) bool {
	if authz.Authorize(p, authz.ActionAdminister) == nil {
		return true
	}
	if op.Owner == "" || op.Owner == OwnerSystem {
		return false
	}
	return authz.Authorize(p, authz.ActionReadOwn) == nil && op.Owner == p.User
}

var (
	// ErrNotFound means the registry holds no operation with that ID.
	ErrNotFound = errors.New("operation not found")
	// ErrIllegalTransition means the move is not in the transition table, for example out of a
	// terminal state.
	ErrIllegalTransition = errors.New("illegal operation state change")
)

const (
	// KeepFinished is the most finished operations the registry keeps. Unfinished ones are always kept.
	KeepFinished = 200
	// FinishedFor is how long a finished operation is kept after it finished.
	FinishedFor = time.Hour
)

type entry struct {
	Operation
	key string // set by Join; one unfinished operation per key
}

// Registry holds operations in memory. It is safe for concurrent use. Create it with NewRegistry.
type Registry struct {
	now func() time.Time

	mu   sync.Mutex
	ops  map[string]*entry
	keys map[string]string // key → ID of the unfinished operation that holds it
}

// NewRegistry returns an empty registry. now is the clock; nil means time.Now.
func NewRegistry(now func() time.Time) *Registry {
	if now == nil {
		now = time.Now
	}
	return &Registry{now: now, ops: map[string]*entry{}, keys: map[string]string{}}
}

// Start records a new queued operation and returns it.
func (r *Registry) Start(spec Spec) Operation {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.startLocked(spec, "")
}

// Join returns the unfinished operation that holds key, or starts a new one for spec that holds it
// until it finishes. started reports which. A feed update uses it so that asking twice follows the
// same update.
func (r *Registry) Join(key string, spec Spec) (op Operation, started bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.keys[key]; ok {
		return r.ops[id].snapshot(), false
	}
	return r.startLocked(spec, key), true
}

// StartAlone starts spec, holding key like Join, only when no operation is unfinished, so it runs
// alone. Otherwise it starts nothing and returns an unfinished operation. A restore uses it.
func (r *Registry) StartAlone(key string, spec Spec) (op Operation, started bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.ops {
		if !e.State.Terminal() {
			return e.snapshot(), false
		}
	}
	return r.startLocked(spec, key), true
}

func (r *Registry) startLocked(spec Spec, key string) Operation {
	r.pruneLocked()
	now := r.now().UTC()
	e := &entry{Operation: Operation{ID: newID(), Kind: spec.Kind, Label: spec.Label, FeedID: spec.FeedID, Owner: spec.Owner, State: Queued, Created: now, Updated: now}, key: key}
	r.ops[e.ID] = e
	if key != "" {
		r.keys[key] = e.ID
	}
	return e.snapshot()
}

// Discard forgets an operation whose request was refused after it was started, so it never
// appears. It does nothing for an unknown ID.
func (r *Registry) Discard(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.ops[id]; ok {
		r.releaseLocked(e)
		delete(r.ops, id)
	}
}

// Get returns the operation with id when p may see it. An operation p may not see is reported as
// missing, so its existence is not revealed.
func (r *Registry) Get(p authz.Principal, id string) (Operation, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	e, ok := r.ops[id]
	if !ok || !Visible(p, e.Operation) {
		return Operation{}, false
	}
	return e.snapshot(), true
}

// List returns the operations p may see, newest first.
func (r *Registry) List(p authz.Principal) []Operation {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	out := []Operation{}
	for _, e := range r.ops {
		if Visible(p, e.Operation) {
			out = append(out, e.snapshot())
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.After(out[j].Created)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Unfinished returns every queued or running operation, newest first. It is for internal checks
// such as refusing a permanent deletion while a job for the feed is active.
func (r *Registry) Unfinished() []Operation {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	out := []Operation{}
	for _, e := range r.ops {
		if !e.State.Terminal() {
			out = append(out, e.snapshot())
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.After(out[j].Created)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Running marks an operation as started.
func (r *Registry) Running(id string) error {
	return r.move(id, Running, func(*entry) {})
}

// Progress reports how much of a running operation is done, from 0 to 1. Values outside that range
// are clamped, and NaN means unknown. A queued operation that reports progress has started.
func (r *Registry) Progress(id string, done float64) error {
	return r.move(id, Running, func(e *entry) {
		if math.IsNaN(done) {
			e.Progress = nil
			return
		}
		done = math.Min(math.Max(done, 0), 1)
		e.Progress = &done
	})
}

// Succeed marks an operation as finished successfully.
func (r *Registry) Succeed(id string) error {
	return r.move(id, Succeeded, func(e *entry) {
		one := 1.0
		e.Progress = &one
	})
}

// Fail marks an operation as failed with a message for the user.
func (r *Registry) Fail(id, message string) error {
	return r.move(id, Failed, func(e *entry) { e.Error = message })
}

// Cancel marks an operation as cancelled.
func (r *Registry) Cancel(id string) error {
	return r.move(id, Cancelled, func(*entry) {})
}

// move changes an operation's state to to when the transition table allows it, then applies
// change. A terminal operation gives up its key.
func (r *Registry) move(id string, to State, change func(*entry)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.ops[id]
	if !ok {
		return ErrNotFound
	}
	if !canMove(e.State, to) {
		return ErrIllegalTransition
	}
	e.State = to
	e.Updated = r.now().UTC()
	change(e)
	if to.Terminal() {
		r.releaseLocked(e)
	}
	return nil
}

func (r *Registry) releaseLocked(e *entry) {
	if e.key != "" && r.keys[e.key] == e.ID {
		delete(r.keys, e.key)
	}
}

// pruneLocked drops finished operations older than FinishedFor, then the oldest finished ones
// beyond KeepFinished. Unfinished operations are never dropped.
func (r *Registry) pruneLocked() {
	cutoff := r.now().Add(-FinishedFor)
	var finished []*entry
	for id, e := range r.ops {
		if !e.State.Terminal() {
			continue
		}
		if e.Updated.Before(cutoff) {
			delete(r.ops, id)
			continue
		}
		finished = append(finished, e)
	}
	if len(finished) <= KeepFinished {
		return
	}
	sort.Slice(finished, func(i, j int) bool { return finished[i].Updated.After(finished[j].Updated) })
	for _, e := range finished[KeepFinished:] {
		delete(r.ops, e.ID)
	}
}

func (e *entry) snapshot() Operation {
	op := e.Operation
	if op.Progress != nil {
		done := *op.Progress
		op.Progress = &done
	}
	return op
}

// newID returns a random 128-bit ID in hex.
func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // never returns an error since Go 1.24
	return hex.EncodeToString(b[:])
}
