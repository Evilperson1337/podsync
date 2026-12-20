package signal

import "testing"

func TestFeedRuleCannotMatchOtherFeedOrGlobalEvent(t *testing.T) {
	rule := Rule{Name: "one", Types: []Type{UpdateFailed, StorageNearlyFull}, FeedID: "a", MinSeverity: Info, Enabled: true}
	if !rule.Matches(Event{Type: UpdateFailed, Severity: Warning, FeedID: "a"}) {
		t.Fatal("own feed did not match")
	}
	if rule.Matches(Event{Type: UpdateFailed, Severity: Warning, FeedID: "b"}) {
		t.Fatal("other feed matched")
	}
	if rule.Matches(Event{Type: StorageNearlyFull, Severity: Critical}) {
		t.Fatal("global event matched feed rule")
	}
}

func TestRuleMinimumSeverity(t *testing.T) {
	rule := Rule{Name: "serious", Types: []Type{UpdateSucceeded, UpdateFailed}, MinSeverity: Warning, Enabled: true}
	if rule.Matches(Event{Type: UpdateSucceeded, Severity: Info, FeedID: "a"}) {
		t.Fatal("info event matched warning threshold")
	}
	if !rule.Matches(Event{Type: UpdateFailed, Severity: Warning, FeedID: "a"}) {
		t.Fatal("warning event missed threshold")
	}
	if err := (Rule{Name: "expression", Types: []Type{"arbitrary"}, MinSeverity: Info}).Validate(); err == nil {
		t.Fatal("unknown type accepted")
	}
}
