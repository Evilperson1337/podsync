// Package signal defines the fixed events and rules used by Signal Desk.
package signal

import (
	"fmt"
	"strings"
)

type Type string
type Severity string

const (
	Info     Severity = "info"
	Warning  Severity = "warning"
	Critical Severity = "critical"
)

const (
	UpdateFailed    Type = "update_failed"
	UpdateSucceeded Type = "update_succeeded"
	FeedRetired     Type = "feed_retired"
	FeedRestored    Type = "feed_restored"
	// FeedStateCorrected records that startup changed a feed's schedule or
	// update gate to match its stored lifecycle state.
	FeedStateCorrected Type = "feed_state_corrected"
	// FeedDeleted records that a retired feed was permanently deleted.
	FeedDeleted       Type = "feed_deleted"
	StorageNearlyFull Type = "storage_nearly_full"
)

type Definition struct {
	Type       Type     `json:"type"`
	Label      string   `json:"label"`
	Severity   Severity `json:"severity"`
	FeedScoped bool     `json:"feed_scoped"`
}

var definitions = []Definition{
	{UpdateFailed, "Update failed", Warning, true},
	{UpdateSucceeded, "Update succeeded", Info, true},
	{FeedRetired, "Feed retired", Warning, true},
	{FeedRestored, "Feed restored", Info, true},
	{FeedStateCorrected, "Feed state corrected", Warning, true},
	{FeedDeleted, "Feed deleted", Warning, true},
	{StorageNearlyFull, "Storage nearly full", Critical, false},
}

func Catalogue() []Definition { return append([]Definition(nil), definitions...) }

func Lookup(kind Type) (Definition, bool) {
	for _, definition := range definitions {
		if definition.Type == kind {
			return definition, true
		}
	}
	return Definition{}, false
}

func rank(value Severity) int {
	switch value {
	case Info:
		return 1
	case Warning:
		return 2
	case Critical:
		return 3
	default:
		return 0
	}
}

type Event struct {
	ID         string   `json:"id"`
	Type       Type     `json:"type"`
	Severity   Severity `json:"severity"`
	FeedID     string   `json:"feed_id,omitempty"`
	OccurredAt string   `json:"occurred_at"`
}

type Rule struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Types       []Type   `json:"types"`
	FeedID      string   `json:"feed_id,omitempty"`
	MinSeverity Severity `json:"min_severity"`
	Enabled     bool     `json:"enabled"`
}

func (r Rule) Validate() error {
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 120 {
		return fmt.Errorf("rule name is required and must be at most 120 characters")
	}
	if len(r.Types) == 0 {
		return fmt.Errorf("select at least one event type")
	}
	if rank(r.MinSeverity) == 0 {
		return fmt.Errorf("unknown minimum severity")
	}
	for _, kind := range r.Types {
		if _, ok := Lookup(kind); !ok {
			return fmt.Errorf("unknown event type %q", kind)
		}
	}
	return nil
}

func (r Rule) Matches(event Event) bool {
	if !r.Enabled || rank(event.Severity) < rank(r.MinSeverity) || (r.FeedID != "" && r.FeedID != event.FeedID) {
		return false
	}
	for _, kind := range r.Types {
		if kind == event.Type {
			return true
		}
	}
	return false
}
