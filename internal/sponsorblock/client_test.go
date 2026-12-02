package sponsorblock

import (
	"context"
	"encoding/json"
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

// TestSkipSegmentsRequestsEveryCategory guards against the API's default of returning only the
// "sponsor" category when none is requested.
func TestSkipSegmentsRequestsEveryCategory(t *testing.T) {
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.Unmarshal([]byte(r.URL.Query().Get("categories")), &requested); err != nil {
			t.Errorf("categories is not a JSON array: %v", err)
		}
		_, _ = w.Write([]byte(`[{"category":"intro","segment":[0,5],"votes":7,"locked":1,"videoDuration":212.5}]`))
	}))
	defer server.Close()
	client := NewClient(server.Client())
	client.baseURL = server.URL

	segments, err := client.SkipSegments(context.Background(), "v1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sponsor", "intro", "outro", "selfpromo"} {
		found := false
		for _, got := range requested {
			found = found || got == want
		}
		if !found {
			t.Errorf("category %q was not requested: %v", want, requested)
		}
	}
	if len(segments) != 1 || segments[0].Votes != 7 || !segments[0].Locked || segments[0].VideoDuration != 212.5 {
		t.Fatalf("unexpected segment metadata: %+v", segments)
	}
}

func TestSkipSegmentsRetriesTransientFailures(t *testing.T) {
	retryBackoff = time.Millisecond
	defer func() { retryBackoff = 500 * time.Millisecond }()

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`[{"category":"sponsor","segment":[1,2]}]`))
	}))
	defer server.Close()
	client := NewClient(server.Client())
	client.baseURL = server.URL

	segments, err := client.SkipSegments(context.Background(), "v1")
	if err != nil || len(segments) != 1 || calls != 3 {
		t.Fatalf("expected success on the third attempt, got segments=%v err=%v calls=%d", segments, err, calls)
	}
}

func TestSkipSegmentsGivesUpAndDoesNotRetryNotFound(t *testing.T) {
	retryBackoff = time.Millisecond
	defer func() { retryBackoff = 500 * time.Millisecond }()

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	client := NewClient(server.Client())
	client.baseURL = server.URL
	if _, err := client.SkipSegments(context.Background(), "v1"); err == nil || calls != maxAttempts {
		t.Fatalf("expected an error after %d attempts, got err=%v calls=%d", maxAttempts, err, calls)
	}
	server.Close()

	calls = 0
	missing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusNotFound)
	}))
	defer missing.Close()
	client = NewClient(missing.Client())
	client.baseURL = missing.URL
	if segments, err := client.SkipSegments(context.Background(), "v1"); err != nil || segments != nil || calls != 1 {
		t.Fatalf("a 404 is final: segments=%v err=%v calls=%d", segments, err, calls)
	}
}
