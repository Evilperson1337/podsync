// Package logbuf keeps recent log entries in memory so the admin interface can show and search them.
// It is a logrus hook: entries are copied as they are logged, so it adds nothing to where logs are
// written.
package logbuf

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/redact"
)

const (
	// DefaultCapacity is how many entries a Buffer keeps when created with New(0).
	DefaultCapacity = 10000
	maxMessage      = 4000
	maxFieldValue   = 500
	defaultLimit    = 300
	maxLimit        = 2000
)

// sensitiveField matches field names whose values are never kept.
var sensitiveField = regexp.MustCompile(`(?i)(token|secret|password|passwd|authorization|cookie|api[_-]?key|credential)`)

// Entry is one log event.
type Entry struct {
	// Seq numbers entries in the order they were logged, starting at 1.
	Seq     uint64            `json:"seq"`
	Time    time.Time         `json:"time"`
	Level   string            `json:"level"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

// Buffer is a bounded, concurrency-safe store of the most recent log entries.
type Buffer struct {
	mu      sync.Mutex
	entries []Entry // ring of at most capacity entries
	start   int     // index of the oldest entry once the ring is full
	next    uint64  // sequence number of the next entry
	cap     int
}

// New creates a Buffer holding up to capacity entries (DefaultCapacity when capacity is not positive).
func New(capacity int) *Buffer {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &Buffer{cap: capacity, next: 1}
}

// Levels implements logrus.Hook: every level is captured, as far as the logger itself emits it.
func (b *Buffer) Levels() []log.Level { return log.AllLevels }

// Fire implements logrus.Hook.
func (b *Buffer) Fire(entry *log.Entry) error {
	b.Add(entry.Time, entry.Level.String(), entry.Message, entry.Data)
	return nil
}

// Add stores one event. Messages and field values have URL queries, credentials and secret-like
// pairs redacted, fields whose names look like secrets are replaced, and long text is cut.
func (b *Buffer) Add(at time.Time, level, message string, data map[string]interface{}) {
	e := Entry{Time: at, Level: level, Message: truncate(redact.Text(message), maxMessage)}
	if len(data) > 0 {
		e.Fields = make(map[string]string, len(data))
		for key, value := range data {
			if sensitiveField.MatchString(key) {
				e.Fields[key] = "***"
				continue
			}
			e.Fields[key] = truncate(redact.Text(fmt.Sprint(value)), maxFieldValue)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	e.Seq = b.next
	b.next++
	if len(b.entries) < b.cap {
		b.entries = append(b.entries, e)
		return
	}
	b.entries[b.start] = e
	b.start = (b.start + 1) % b.cap
}

func truncate(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return text[:max] + "…"
}

// Query selects entries. Zero values mean no restriction.
type Query struct {
	// Level keeps entries at this level or more severe ("debug" shows everything).
	Level string
	// Text keeps entries whose message, field names or field values contain it, ignoring case.
	Text string
	// Field keeps entries whose fields include every key=value pair given.
	Field map[string]string
	// Since keeps entries after this sequence number; Before keeps entries before it.
	Since  uint64
	Before uint64
	// Limit bounds the result (default 300, at most 2000). The newest matching entries are returned,
	// oldest first.
	Limit int
}

// Result is the answer to a Query.
type Result struct {
	Entries []Entry `json:"entries"`
	// Newest is the sequence number of the newest entry in the buffer, for polling with Since.
	Newest uint64 `json:"newest"`
	// Oldest is the sequence number of the oldest entry still in the buffer.
	Oldest uint64 `json:"oldest"`
	// More reports that older matching entries exist before the first returned one.
	More bool `json:"more"`
	// Buffered is how many entries the buffer holds in total.
	Buffered int `json:"buffered"`
}

var severity = map[string]int{"panic": 0, "fatal": 1, "error": 2, "warning": 3, "warn": 3, "info": 4, "debug": 5, "trace": 6}

// Query returns matching entries, newest last.
func (b *Buffer) Query(q Query) Result {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	maxSeverity, haveLevel := severity[strings.ToLower(q.Level)]
	needle := strings.ToLower(q.Text)

	b.mu.Lock()
	ordered := make([]Entry, 0, len(b.entries))
	ordered = append(ordered, b.entries[b.start:]...)
	ordered = append(ordered, b.entries[:b.start]...)
	buffered := len(b.entries)
	b.mu.Unlock()

	result := Result{Entries: []Entry{}, Buffered: buffered}
	if buffered > 0 {
		result.Oldest, result.Newest = ordered[0].Seq, ordered[buffered-1].Seq
	}
	var matched []Entry
	for _, e := range ordered {
		if q.Since > 0 && e.Seq <= q.Since {
			continue
		}
		if q.Before > 0 && e.Seq >= q.Before {
			continue
		}
		if haveLevel && severity[e.Level] > maxSeverity {
			continue
		}
		if !matchesFields(e, q.Field) || (needle != "" && !containsText(e, needle)) {
			continue
		}
		matched = append(matched, e)
	}
	if len(matched) > limit {
		matched = matched[len(matched)-limit:]
		result.More = true
	}
	// With no restriction on the old end, the buffer may still hold older entries that did not match.
	if len(matched) > 0 && q.Since == 0 {
		result.More = result.More || hasOlderMatch(ordered, matched[0].Seq, q, maxSeverity, haveLevel, needle)
	}
	result.Entries = append(result.Entries, matched...)
	return result
}

func hasOlderMatch(ordered []Entry, before uint64, q Query, maxSeverity int, haveLevel bool, needle string) bool {
	i := sort.Search(len(ordered), func(i int) bool { return ordered[i].Seq >= before })
	for _, e := range ordered[:i] {
		if haveLevel && severity[e.Level] > maxSeverity {
			continue
		}
		if matchesFields(e, q.Field) && (needle == "" || containsText(e, needle)) {
			return true
		}
	}
	return false
}

func matchesFields(e Entry, want map[string]string) bool {
	for key, value := range want {
		if e.Fields[key] != value {
			return false
		}
	}
	return true
}

func containsText(e Entry, needle string) bool {
	if strings.Contains(strings.ToLower(e.Message), needle) {
		return true
	}
	for key, value := range e.Fields {
		if strings.Contains(strings.ToLower(key), needle) || strings.Contains(strings.ToLower(value), needle) {
			return true
		}
	}
	return false
}
