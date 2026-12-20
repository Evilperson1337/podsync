package signal

import (
	"errors"
	"testing"
	"time"
)

func TestSelectMatchingRulesFeedSpecificReplacesGlobal(t *testing.T) {
	global := Rule{ID: 1, Name: "global", Types: []Type{UpdateFailed}, MinSeverity: Info, Enabled: true}
	specific := Rule{ID: 2, Name: "specific", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicySuppress}
	event := Event{Type: UpdateFailed, Severity: Warning, FeedID: "one"}
	matched := SelectMatchingRules([]Rule{global, specific}, event)
	if len(matched) != 1 || matched[0].ID != specific.ID {
		t.Fatalf("expected feed-specific rule only, got %+v", matched)
	}
	other := SelectMatchingRules([]Rule{global, specific}, Event{Type: UpdateFailed, Severity: Warning, FeedID: "two"})
	if len(other) != 1 || other[0].ID != global.ID {
		t.Fatalf("other feed should fall back to global rule, got %+v", other)
	}
}

func TestRuleReasonFilterAndPolicyDefaults(t *testing.T) {
	rule := Rule{Name: "reason", Types: []Type{UpdateFailed}, MinSeverity: Info, Enabled: true, Reason: "provider_down"}
	if !rule.Matches(Event{Type: UpdateFailed, Severity: Warning, FeedID: "one", Reason: "provider_down"}) {
		t.Fatal("matching reason did not match")
	}
	if rule.Matches(Event{Type: UpdateFailed, Severity: Warning, FeedID: "one", Reason: "other"}) {
		t.Fatal("different reason matched")
	}
	any := Rule{Name: "any", Types: []Type{UpdateFailed}, MinSeverity: Info, Enabled: true}
	if !any.Matches(Event{Type: UpdateFailed, Severity: Warning, FeedID: "one", Reason: "other"}) {
		t.Fatal("empty reason filter must match every reason")
	}
	normalized := any.Normalize()
	if normalized.Policy != PolicyImmediate {
		t.Fatalf("empty policy normalized to %q", normalized.Policy)
	}
	aggregate := (Rule{Name: "agg", Types: []Type{UpdateFailed}, MinSeverity: Info, Enabled: true, Policy: PolicyAggregate}).Normalize()
	if aggregate.GroupWindowSeconds != DefaultGroupWindowSeconds {
		t.Fatalf("aggregate default window = %d", aggregate.GroupWindowSeconds)
	}
	for _, bad := range []Rule{
		{Name: "bad policy", Types: []Type{UpdateFailed}, MinSeverity: Info, Policy: "expression"},
		{Name: "bad window", Types: []Type{UpdateFailed}, MinSeverity: Info, Policy: PolicyAggregate, GroupWindowSeconds: -1},
		{Name: "bad cooldown", Types: []Type{UpdateFailed}, MinSeverity: Info, CooldownSeconds: 604801},
		{Name: "bad reason", Types: []Type{UpdateFailed}, MinSeverity: Info, Reason: string(make([]byte, 121))},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("invalid rule %q was accepted", bad.Name)
		}
	}
}

func TestCheckRuleConflicts(t *testing.T) {
	base := Rule{ID: 1, Name: "base", Types: []Type{UpdateFailed, FeedRetired}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicyImmediate}
	cases := []struct {
		name      string
		candidate Rule
		existing  []Rule
		conflict  string
	}{
		{
			name:      "different policy on same scope and type",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicySuppress},
			existing:  []Rule{base},
			conflict:  "base",
		},
		{
			name:      "different cooldown on same scope and type",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicyImmediate, CooldownSeconds: 60},
			existing:  []Rule{base},
			conflict:  "base",
		},
		{
			name:      "different aggregate window",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicyAggregate, GroupWindowSeconds: 60},
			existing:  []Rule{{ID: 2, Name: "other", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicyAggregate, GroupWindowSeconds: 120}},
			conflict:  "other",
		},
		{
			name:      "editing self",
			candidate: Rule{ID: 1, Name: "base", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicySuppress},
			existing:  []Rule{base},
		},
		{
			name:      "disabled existing",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicySuppress},
			existing:  []Rule{{ID: 2, Name: "other", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: false, Policy: PolicyImmediate}},
		},
		{
			name:      "disabled candidate",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: false, Policy: PolicySuppress},
			existing:  []Rule{base},
		},
		{
			name:      "feed specific versus global",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "", MinSeverity: Info, Enabled: true, Policy: PolicySuppress},
			existing:  []Rule{base},
		},
		{
			name:      "different feeds",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "two", MinSeverity: Info, Enabled: true, Policy: PolicySuppress},
			existing:  []Rule{base},
		},
		{
			name:      "disjoint types",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateSucceeded}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicySuppress},
			existing:  []Rule{base},
		},
		{
			name:      "disjoint reasons",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicySuppress, Reason: "b"},
			existing:  []Rule{{ID: 2, Name: "other", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicyImmediate, Reason: "a"}},
		},
		{
			name:      "identical route deduplicated",
			candidate: Rule{Name: "candidate", Types: []Type{UpdateFailed}, FeedID: "one", MinSeverity: Info, Enabled: true, Policy: PolicyImmediate},
			existing:  []Rule{base},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := CheckRuleConflicts(test.candidate, test.existing)
			if test.conflict == "" {
				if err != nil {
					t.Fatalf("unexpected conflict: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected conflict")
			}
			var typed *RuleConflictError
			if !errors.As(err, &typed) || typed.RuleName != test.conflict || !errors.Is(err, ErrRuleConflict) {
				t.Fatalf("conflict error = %#v", err)
			}
		})
	}
}

func TestQuietHoursAndDigestSchedule(t *testing.T) {
	settings := DefaultSettings()
	if settings.QuietHoursEnabled || !settings.CriticalFallback || settings.QuietStartMinute != 1320 || settings.QuietEndMinute != 420 || settings.DigestHour != 8 {
		t.Fatalf("unexpected defaults: %+v", settings)
	}
	if err := settings.Validate(); err != nil {
		t.Fatal(err)
	}
	settings.QuietHoursEnabled = true
	quiet := time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)
	if !settings.QuietActive(quiet) {
		t.Fatal("23:30 should be quiet")
	}
	if got := settings.QuietEnd(quiet); !got.Equal(time.Date(2026, 1, 2, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("quiet end = %s", got)
	}
	morning := time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)
	if !settings.QuietActive(morning) {
		t.Fatal("02:00 should be quiet across midnight")
	}
	if got := settings.QuietEnd(morning); !got.Equal(time.Date(2026, 1, 2, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("morning quiet end = %s", got)
	}
	atEnd := time.Date(2026, 1, 2, 7, 0, 0, 0, time.UTC)
	if settings.QuietActive(atEnd) {
		t.Fatal("quiet end minute is excluded")
	}
	if got := settings.AdjustDueForQuiet(quiet, Critical); !got.Equal(quiet) {
		t.Fatal("critical due time must not move")
	}
	if got := settings.AdjustDueForQuiet(quiet, Warning); !got.Equal(time.Date(2026, 1, 2, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("warning due time = %s", got)
	}
	beforeDigest := time.Date(2026, 1, 1, 7, 59, 59, 0, time.UTC)
	if got := settings.NextDigestAfter(beforeDigest); !got.Equal(time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("next digest before 08:00 = %s", got)
	}
	atDigest := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	if got := settings.NextDigestAfter(atDigest); !got.Equal(time.Date(2026, 1, 2, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("next digest at 08:00 = %s", got)
	}
	bad := settings
	bad.QuietEndMinute = bad.QuietStartMinute
	if bad.Validate() == nil {
		t.Fatal("equal quiet start and end accepted")
	}
	bad = settings
	bad.DigestHour = 24
	if bad.Validate() == nil {
		t.Fatal("digest hour 24 accepted")
	}
}
