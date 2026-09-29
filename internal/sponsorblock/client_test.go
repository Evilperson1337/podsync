package sponsorblock

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSkipSegments(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("videoID") != "v123" {
			t.Fatalf("unexpected video id: %s", r.URL.Query().Get("videoID"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"category":"intro","segment":[0,12.5]},
			{"category":"sponsor","segment":[30,60]}
		]`))
	}))
	defer server.Close()

	client := NewClient(server.Client())
	client.baseURL = server.URL

	segments, err := client.SkipSegments(context.Background(), "v123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(segments) != 2 {
		t.Fatalf("expected 2 segments, got %d", len(segments))
	}
	if segments[0].Category != "intro" || segments[0].End != 12500*time.Millisecond {
		t.Fatalf("unexpected first segment: %+v", segments[0])
	}
}

// TestSkipSegmentsSortsByStart uses deliberately out-of-order server output to verify SkipSegments
// sorts its result, rather than merely passing the API's own ordering through.
func TestSkipSegmentsSortsByStart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"category":"sponsor","segment":[30,60]},
			{"category":"intro","segment":[0,12.5]}
		]`))
	}))
	defer server.Close()

	client := NewClient(server.Client())
	client.baseURL = server.URL

	segments, err := client.SkipSegments(context.Background(), "v123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(segments) != 2 || segments[0].Category != "intro" || segments[1].Category != "sponsor" {
		t.Fatalf("expected segments sorted by start time, got %+v", segments)
	}
}

func TestSkipSegmentsEmptyVideoID(t *testing.T) {
	client := NewClient(nil)
	if _, err := client.SkipSegments(context.Background(), ""); err == nil {
		t.Fatal("expected an error for an empty video id")
	}
}

// TestSkipSegmentsNotFoundIsNotAnError locks in a specific, non-obvious API contract: a video with
// no submitted segments (HTTP 404) must return (nil, nil), not an error, since the caller (feed
// filtering) treats "no segments" as a normal, common case rather than a failure.
func TestSkipSegmentsNotFoundIsNotAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client := NewClient(server.Client())
	client.baseURL = server.URL

	segments, err := client.SkipSegments(context.Background(), "v123")
	if err != nil {
		t.Fatalf("expected no error for 404, got: %v", err)
	}
	if segments != nil {
		t.Fatalf("expected nil segments for 404, got: %+v", segments)
	}
}

func TestSkipSegmentsUnexpectedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	client := NewClient(server.Client())
	client.baseURL = server.URL

	if _, err := client.SkipSegments(context.Background(), "v123"); err == nil {
		t.Fatal("expected an error for a 500 response")
	}
}

func TestSkipSegmentsMalformedJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{not valid json`))
	}))
	defer server.Close()

	client := NewClient(server.Client())
	client.baseURL = server.URL

	if _, err := client.SkipSegments(context.Background(), "v123"); err == nil {
		t.Fatal("expected an error for malformed JSON")
	}
}

// TestSkipSegmentsMalformedSegment covers a segment array with fewer than the required two
// (start/end) elements, which a real API response should never produce but which must not panic
// or silently succeed if it does.
func TestSkipSegmentsMalformedSegment(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"category":"sponsor","segment":[30]}]`))
	}))
	defer server.Close()

	client := NewClient(server.Client())
	client.baseURL = server.URL

	if _, err := client.SkipSegments(context.Background(), "v123"); err == nil {
		t.Fatal("expected an error for a malformed segment")
	}
}

func TestFilterSegmentsEmptyInputs(t *testing.T) {
	segments := []Segment{{Category: "sponsor"}}
	if got := FilterSegments(nil, []string{"sponsor"}); got != nil {
		t.Fatalf("expected nil for no segments, got %+v", got)
	}
	if got := FilterSegments(segments, nil); got != nil {
		t.Fatalf("expected nil for no categories, got %+v", got)
	}
}

func TestFilterSegments(t *testing.T) {
	segments := []Segment{
		{Category: "intro", Start: 0, End: 10 * time.Second},
		{Category: "sponsor", Start: 10 * time.Second, End: 20 * time.Second},
	}
	filtered := FilterSegments(segments, []string{"sponsor"})
	if len(filtered) != 1 {
		t.Fatalf("expected 1 segment, got %d", len(filtered))
	}
	if filtered[0].Category != "sponsor" {
		t.Fatalf("unexpected segment: %+v", filtered[0])
	}
}
