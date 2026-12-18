// Package signal defines the fixed events and rules used by Signal Desk.
package signal

import (
	"errors"
	"fmt"
	"strings"
)

type Type string
type Severity string
type Policy string

const (
	Info     Severity = "info"
	Warning  Severity = "warning"
	Critical Severity = "critical"
)

const (
	PolicyImmediate   Policy = "immediate"
	PolicyAggregate   Policy = "aggregate"
	PolicyDigest      Policy = "daily_digest"
	PolicyDailyDigest        = PolicyDigest
	PolicySuppress    Policy = "suppress"
)

const (
	DefaultGroupWindowSeconds = 900
	DefaultQuietStartMinute   = 22 * 60
	DefaultQuietEndMinute     = 7 * 60
	DefaultDigestHour         = 8
)

const (
	UpdateFailed    Type = "update_failed"
	UpdateSucceeded Type = "update_succeeded"
	FeedRetired     Type = "feed_retired"
	FeedRestored    Type = "feed_restored"
	FeedPaused      Type = "feed_paused"
	FeedResumed     Type = "feed_resumed"
	FeedArchived    Type = "feed_archived"
	FeedUnpublished Type = "feed_unpublished"
	FeedRepublished Type = "feed_republished"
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
	{FeedPaused, "Feed paused", Info, true},
	{FeedResumed, "Feed resumed", Info, true},
	{FeedArchived, "Feed archived", Warning, true},
	{FeedUnpublished, "Feed unpublished", Warning, true},
	{FeedRepublished, "Feed republished", Info, true},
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

// EventSummary is the safe detail stored for each event coalesced into an
// aggregate or daily digest delivery. It never holds URLs or secrets.
type EventSummary struct {
	ID         string   `json:"id"`
	Type       Type     `json:"type"`
	Severity   Severity `json:"severity"`
	FeedID     string   `json:"feed_id,omitempty"`
	OccurredAt string   `json:"occurred_at"`
	Reason     string   `json:"reason,omitempty"`
}

type Event struct {
	ID         string   `json:"id"`
	Type       Type     `json:"type"`
	Severity   Severity `json:"severity"`
	FeedID     string   `json:"feed_id,omitempty"`
	OccurredAt string   `json:"occurred_at"`
	Reason     string   `json:"reason,omitempty"`
	// DeliveryPolicy, EventCount and Events are set only on an aggregate or
	// daily digest delivery. Immediate deliveries omit them.
	DeliveryPolicy string         `json:"delivery_policy,omitempty"`
	EventCount     int            `json:"event_count,omitempty"`
	Events         []EventSummary `json:"events,omitempty"`
}

type Rule struct {
	ID                 int64    `json:"id"`
	Name               string   `json:"name"`
	Types              []Type   `json:"types"`
	FeedID             string   `json:"feed_id,omitempty"`
	MinSeverity        Severity `json:"min_severity"`
	Enabled            bool     `json:"enabled"`
	Policy             Policy   `json:"policy"`
	GroupWindowSeconds int      `json:"group_window_seconds,omitempty"`
	CooldownSeconds    int      `json:"cooldown_seconds,omitempty"`
	Reason             string   `json:"reason,omitempty"`
}

// Normalize fills in the compatible defaults for older rules: an empty policy is
// immediate and an aggregate rule without a window uses the 15-minute default.
func (r Rule) Normalize() Rule {
	if r.Policy == "" {
		r.Policy = PolicyImmediate
	}
	if r.Policy == "digest" {
		r.Policy = PolicyDigest
	}
	if r.Policy == PolicyAggregate && r.GroupWindowSeconds == 0 {
		r.GroupWindowSeconds = DefaultGroupWindowSeconds
	}
	return r
}

func (r Rule) EffectiveGroupWindow() int {
	r = r.Normalize()
	if r.Policy != PolicyAggregate {
		return 0
	}
	return r.GroupWindowSeconds
}

func (r Rule) Validate() error {
	r = r.Normalize()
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
	switch r.Policy {
	case PolicyImmediate, PolicyAggregate, PolicyDigest, PolicySuppress:
	default:
		return fmt.Errorf("unknown delivery policy %q", r.Policy)
	}
	if r.GroupWindowSeconds < 0 || r.GroupWindowSeconds > 604800 {
		return fmt.Errorf("group window must be from 0 seconds to 7 days")
	}
	if r.CooldownSeconds < 0 || r.CooldownSeconds > 604800 {
		return fmt.Errorf("cooldown must be from 0 seconds to 7 days")
	}
	if len(r.Reason) > 120 {
		return fmt.Errorf("reason filter must be at most 120 characters")
	}
	return nil
}

func (r Rule) Matches(event Event) bool {
	r = r.Normalize()
	if !r.Enabled || rank(event.Severity) < rank(r.MinSeverity) {
		return false
	}
	if r.FeedID != "" && r.FeedID != event.FeedID {
		return false
	}
	if r.Reason != "" && r.Reason != event.Reason {
		return false
	}
	for _, kind := range r.Types {
		if kind == event.Type {
			return true
		}
	}
	return false
}

// SelectMatchingRules applies feed-specific precedence: matching enabled
// feed-specific rules replace global matches for that event.
func SelectMatchingRules(rules []Rule, event Event) []Rule {
	matched := make([]Rule, 0, len(rules))
	feedSpecific := make([]Rule, 0, len(rules))
	for _, rule := range rules {
		if !rule.Matches(event) {
			continue
		}
		matched = append(matched, rule)
		if rule.FeedID != "" {
			feedSpecific = append(feedSpecific, rule)
		}
	}
	if len(feedSpecific) > 0 {
		return feedSpecific
	}
	return matched
}

var ErrRuleConflict = errors.New("conflicting enabled signal rules")

// RuleConflictError is returned when an enabled rule would overlap another
// enabled rule on the same scope and event types with a different route.
type RuleConflictError struct {
	RuleID         int64  `json:"rule_id,omitempty"`
	RuleName       string `json:"rule_name"`
	CandidateName  string `json:"candidate_name,omitempty"`
	ConflictDetail string `json:"conflict_detail"`
}

func (e *RuleConflictError) Error() string {
	candidate := e.CandidateName
	if candidate == "" {
		candidate = "rule"
	}
	return fmt.Sprintf("rule %q conflicts with enabled rule %q: %s. Nothing was saved.", candidate, e.RuleName, e.ConflictDetail)
}

func (e *RuleConflictError) Unwrap() error { return ErrRuleConflict }

// CheckRuleConflicts refuses an enabled rule overlapping another enabled rule
// with the same feed scope, overlapping event types and reason filters, but a
// different delivery route. Disabled rules, the same rule ID, disjoint reasons
// or types, identical routes and feed-specific versus global scopes do not
// conflict.
func CheckRuleConflicts(candidate Rule, existing []Rule) error {
	candidate = candidate.Normalize()
	if !candidate.Enabled {
		return nil
	}
	for _, other := range existing {
		other = other.Normalize()
		if !other.Enabled || other.ID == candidate.ID || other.FeedID != candidate.FeedID {
			continue
		}
		if !typesOverlap(candidate.Types, other.Types) || !reasonsOverlap(candidate.Reason, other.Reason) {
			continue
		}
		detail := routeDifference(candidate, other)
		if detail == "" {
			continue
		}
		return &RuleConflictError{RuleID: other.ID, RuleName: other.Name, CandidateName: candidate.Name, ConflictDetail: detail}
	}
	return nil
}

func typesOverlap(a, b []Type) bool {
	for _, left := range a {
		for _, right := range b {
			if left == right {
				return true
			}
		}
	}
	return false
}

func reasonsOverlap(a, b string) bool {
	return a == "" || b == "" || a == b
}

func routeDifference(a, b Rule) string {
	parts := make([]string, 0, 3)
	if a.Policy != b.Policy {
		parts = append(parts, fmt.Sprintf("delivery policy %s differs from %s", a.Policy, b.Policy))
	}
	if a.EffectiveGroupWindow() != b.EffectiveGroupWindow() {
		parts = append(parts, fmt.Sprintf("group window %ds differs from %ds", a.EffectiveGroupWindow(), b.EffectiveGroupWindow()))
	}
	if a.CooldownSeconds != b.CooldownSeconds {
		parts = append(parts, fmt.Sprintf("cooldown %ds differs from %ds", a.CooldownSeconds, b.CooldownSeconds))
	}
	return strings.Join(parts, "; ")
}
