package update

import (
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/audiosig"
	log "github.com/sirupsen/logrus"
)

func TestBuildTrimPlanMergesRemoveSegments(t *testing.T) {
	matches := []matchedRule{
		{rule: SignatureRule{Action: "remove_segment"}, result: audiosig.Result{SignatureStart: 10 * time.Second, SignatureEnd: 20 * time.Second}},
		{rule: SignatureRule{Action: "remove_segment"}, result: audiosig.Result{SignatureStart: 18 * time.Second, SignatureEnd: 30 * time.Second}},
	}
	keep := buildTrimPlan(60*time.Second, matches, log.New())
	if len(keep) != 2 {
		t.Fatalf("expected 2 keep ranges, got %d", len(keep))
	}
	if keep[0] != (timeRange{start: 0, end: 10 * time.Second}) {
		t.Fatalf("unexpected first keep range: %+v", keep[0])
	}
	if keep[1] != (timeRange{start: 30 * time.Second, end: 60 * time.Second}) {
		t.Fatalf("unexpected second keep range: %+v", keep[1])
	}
}

// TestBuildTrimOperationClampsToInputBounds covers the two boundary clamps in buildTrimOperation:
// PreSeconds/PostSeconds pushing the operation's range past the start or end of the input must be
// clamped rather than producing a negative start or an end beyond the actual media duration.
func TestBuildTrimOperationClampsToInputBounds(t *testing.T) {
	match := matchedRule{
		rule:   SignatureRule{Action: "cut_before", PreSeconds: 30, PostSeconds: 30},
		result: audiosig.Result{SignatureStart: 5 * time.Second, SignatureEnd: 55 * time.Second},
	}
	op, ok := buildTrimOperation(60*time.Second, match, log.New())
	if !ok {
		t.Fatal("expected a valid trim operation")
	}
	if op.range_ != (timeRange{start: 0, end: 60 * time.Second}) {
		t.Fatalf("expected clamped range [0, 60s], got %+v", op.range_)
	}
}

// TestBuildTrimOperationUnknownActionIsSkipped locks in that an unrecognized rule.Action is ignored
// (ok=false) rather than defaulting to some trim behavior, since a typo'd or future action string
// must not silently trim unintended audio.
func TestBuildTrimOperationUnknownActionIsSkipped(t *testing.T) {
	match := matchedRule{
		rule:   SignatureRule{Action: "delete_everything"},
		result: audiosig.Result{SignatureStart: 5 * time.Second, SignatureEnd: 10 * time.Second},
	}
	if _, ok := buildTrimOperation(60*time.Second, match, log.New()); ok {
		t.Fatal("expected an unknown action to be rejected")
	}
}

// TestBuildTrimPlanCutAfterKeepsOnlyLeadingAudio covers the cut_after action, the counterpart to
// cut_before that the other buildTrimPlan tests don't exercise.
func TestBuildTrimPlanCutAfterKeepsOnlyLeadingAudio(t *testing.T) {
	matches := []matchedRule{
		{rule: SignatureRule{Action: "cut_after"}, result: audiosig.Result{SignatureStart: 40 * time.Second, SignatureEnd: 45 * time.Second}},
	}
	keep := buildTrimPlan(60*time.Second, matches, log.New())
	if len(keep) != 1 || keep[0] != (timeRange{start: 0, end: 40 * time.Second}) {
		t.Fatalf("expected a single keep range [0, 40s], got %+v", keep)
	}
}

// TestBuildTrimPlanRemovingEverythingReturnsEmpty covers the "all audio would be removed" case:
// buildTrimPlan must return an empty plan (which applyMatchedRules treats as "skip trimming")
// rather than a range with start >= end.
func TestBuildTrimPlanRemovingEverythingReturnsEmpty(t *testing.T) {
	matches := []matchedRule{
		{rule: SignatureRule{Action: "remove_segment"}, result: audiosig.Result{SignatureStart: 0, SignatureEnd: 60 * time.Second}},
	}
	keep := buildTrimPlan(60*time.Second, matches, log.New())
	if len(keep) != 0 {
		t.Fatalf("expected no keep ranges, got %+v", keep)
	}
}

func TestBuildTrimPlanCombinesBoundaryAndSegmentTrims(t *testing.T) {
	matches := []matchedRule{
		{rule: SignatureRule{Action: "cut_before"}, result: audiosig.Result{SignatureStart: 5 * time.Second, SignatureEnd: 12 * time.Second}},
		{rule: SignatureRule{Action: "remove_segment"}, result: audiosig.Result{SignatureStart: 20 * time.Second, SignatureEnd: 25 * time.Second}},
		{rule: SignatureRule{Action: "remove_segment"}, result: audiosig.Result{SignatureStart: 40 * time.Second, SignatureEnd: 45 * time.Second}},
	}
	keep := buildTrimPlan(60*time.Second, matches, log.New())
	expected := []timeRange{{start: 12 * time.Second, end: 20 * time.Second}, {start: 25 * time.Second, end: 40 * time.Second}, {start: 45 * time.Second, end: 60 * time.Second}}
	if len(keep) != len(expected) {
		t.Fatalf("expected %d keep ranges, got %d", len(expected), len(keep))
	}
	for i := range expected {
		if keep[i] != expected[i] {
			t.Fatalf("unexpected keep range at %d: %+v", i, keep[i])
		}
	}
}
