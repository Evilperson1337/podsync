package admin

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// A PNG signature is all http.DetectContentType needs.
var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)

// artworkSource serves body at every path and counts requests. When gate is non-nil each request
// waits for it to close.
func artworkOrigin(t *testing.T, body []byte, gate chan struct{}) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if gate != nil {
			<-gate
		}
		w.Header().Set("Content-Type", "image/png") // claimed; the server reads the bytes instead
		_, _ = w.Write(body)
	}))
	t.Cleanup(origin.Close)
	return origin, &hits
}

func artworkServer(t *testing.T, feeds ...FeedRuntime) (*Server, func(string) *httptest.ResponseRecorder) {
	t.Helper()
	srv, database := newTestServer(t, proxyConfig(), fakeRuntime{feeds: feeds})
	require.NoError(t, database.AddFeed(t.Context(), "stored", &model.Feed{ID: "stored", CoverArt: feeds[0].Config.Custom.CoverArt + "?channel"}))
	return srv, func(path string) *httptest.ResponseRecorder { return adminGet(srv, path) }
}

func TestArtworkIsServedFromItsSource(t *testing.T) {
	origin, hits := artworkOrigin(t, pngBytes, nil)
	_, get := artworkServer(t,
		FeedRuntime{Config: &feed.Config{ID: "show", Custom: feed.Custom{CoverArt: origin.URL + "/cover.png"}}},
		FeedRuntime{Config: &feed.Config{ID: "stored"}},
		FeedRuntime{Config: &feed.Config{ID: "bare"}},
	)

	rec := get("/api/v1/feeds/show/artwork?v=1")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "private, max-age=3600", rec.Header().Get("Cache-Control"))
	assert.Equal(t, pngBytes, rec.Body.Bytes())

	require.Equal(t, http.StatusOK, get("/api/v1/feeds/show/artwork").Code)
	assert.Equal(t, int32(1), hits.Load(), "a kept copy is served without asking the source again")

	require.Equal(t, http.StatusOK, get("/api/v1/feeds/stored/artwork").Code, "the image the source reported, when no cover_art is set")
	assert.Equal(t, int32(2), hits.Load())

	assert.Equal(t, http.StatusNotFound, get("/api/v1/feeds/bare/artwork").Code, "a feed with no artwork")
	assert.Equal(t, http.StatusNotFound, get("/api/v1/feeds/nope/artwork").Code, "an unknown feed")
	for _, path := range []string{"/api/v1/feeds/..%2F..%2Fetc%2Fpasswd/artwork", "/api/v1/feeds/%2E%2E/artwork"} {
		rec := get(path)
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
		assert.NotContains(t, rec.Body.String(), "root:", path)
	}
}

func TestArtworkThatIsNotAnImageIsRefused(t *testing.T) {
	html, htmlHits := artworkOrigin(t, []byte("<html><script>alert(1)</script></html>"), nil)
	svg, _ := artworkOrigin(t, []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), nil)
	huge, _ := artworkOrigin(t, append(append([]byte{}, pngBytes...), make([]byte, artworkMaxBytes)...), nil)
	_, get := artworkServer(t,
		FeedRuntime{Config: &feed.Config{ID: "html", Custom: feed.Custom{CoverArt: html.URL}}},
		FeedRuntime{Config: &feed.Config{ID: "svg", Custom: feed.Custom{CoverArt: svg.URL}}},
		FeedRuntime{Config: &feed.Config{ID: "huge", Custom: feed.Custom{CoverArt: huge.URL}}},
		FeedRuntime{Config: &feed.Config{ID: "file", Custom: feed.Custom{CoverArt: "file:///etc/passwd"}}},
	)
	for _, id := range []string{"html", "svg", "huge", "file"} {
		rec := get("/api/v1/feeds/" + id + "/artwork")
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code, id)
		assert.Contains(t, rec.Body.String(), "The artwork could not be fetched.", id)
		assert.Contains(t, rec.Body.String(), "correlation_id", id)
		assert.NotContains(t, rec.Body.String(), "script", id)
	}
	get("/api/v1/feeds/html/artwork")
	assert.Equal(t, int32(1), htmlHits.Load(), "a failed source is not asked again straight away")
}

func TestArtworkFailureIsForgottenAfterAWhile(t *testing.T) {
	origin, hits := artworkOrigin(t, []byte("not an image"), nil)
	cache := newArtworkCache(nil)
	now := time.Now()
	cache.now = func() time.Time { return now }
	_, _, err := cache.get(t.Context(), origin.URL)
	require.Error(t, err)
	now = now.Add(artworkKeepFailure + time.Second)
	_, _, err = cache.get(t.Context(), origin.URL)
	require.Error(t, err)
	assert.Equal(t, int32(2), hits.Load())
}

func TestConcurrentArtworkRequestsShareOneFetch(t *testing.T) {
	gate := make(chan struct{})
	origin, hits := artworkOrigin(t, pngBytes, gate)
	srv, _ := artworkServer(t, FeedRuntime{Config: &feed.Config{ID: "show", Custom: feed.Custom{CoverArt: origin.URL}}})

	var wg sync.WaitGroup
	codes := make([]int, 16)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = adminGet(srv, "/api/v1/feeds/show/artwork").Code
		}(i)
	}
	require.Eventually(t, func() bool { return hits.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	close(gate)
	wg.Wait()
	for _, code := range codes {
		assert.Equal(t, http.StatusOK, code)
	}
	assert.Equal(t, int32(1), hits.Load())
}

func TestArtworkCacheStaysWithinItsBudget(t *testing.T) {
	big := append(append([]byte{}, pngBytes...), make([]byte, artworkMaxBytes-len(pngBytes))...)
	origin, _ := artworkOrigin(t, big, nil)
	cache := newArtworkCache(nil)
	for i := 0; i < artworkCacheBytes/artworkMaxBytes+5; i++ {
		_, _, err := cache.get(t.Context(), origin.URL+"/"+string(rune('a'+i)))
		require.NoError(t, err)
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	assert.LessOrEqual(t, cache.size, artworkCacheBytes)
}

func TestArtworkClientRefusesSpecialAddresses(t *testing.T) {
	for _, address := range []string{"169.254.169.254:80", "[fe80::1]:80", "0.0.0.0:80", "[::]:443", "224.0.0.1:80"} {
		assert.Error(t, refuseSpecialAddresses("tcp", address, nil), address)
	}
	for _, address := range []string{"127.0.0.1:80", "10.1.2.3:443", "192.168.1.10:80", "93.184.216.34:443", "[2606:4700::1]:443"} {
		assert.NoError(t, refuseSpecialAddresses("tcp", address, nil), address)
	}
}
