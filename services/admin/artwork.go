package admin

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
)

// The interface's Content-Security-Policy allows images only from its own origin, so the admin
// server fetches a feed's artwork (configured cover_art, or the image the source reported) and
// serves it from GET /api/v1/feeds/{id}/artwork. Copies are kept in memory for a while.
const (
	artworkMaxBytes   = 5 << 20
	artworkCacheBytes = 64 << 20
	artworkTimeout    = 15 * time.Second
	artworkKeep       = 24 * time.Hour
	// A source that failed is not asked again for a while.
	artworkKeepFailure = 10 * time.Minute
)

// artworkTypes are the image types served. SVG is not one: it can carry script.
var artworkTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true}

type artworkEntry struct {
	ready       chan struct{} // closed once the fetch below has finished
	data        []byte
	contentType string
	err         error
	expires     time.Time
}

// artworkCache fetches artwork once per source and keeps it, up to artworkCacheBytes in all.
// Concurrent requests for the same source share one fetch.
type artworkCache struct {
	client *http.Client
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]*artworkEntry
	size    int
}

func newArtworkCache(client *http.Client) *artworkCache {
	if client == nil {
		client = artworkClient()
	}
	return &artworkCache{client: client, now: time.Now, entries: map[string]*artworkEntry{}}
}

// artworkClient refuses link-local, multicast and unspecified addresses, so a source can never
// point the server at a cloud metadata service. Loopback and private addresses stay allowed:
// cover art on a home server is a normal setup.
func artworkClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: refuseSpecialAddresses}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialer.DialContext
	return &http.Client{
		Transport: transport,
		Timeout:   artworkTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("redirect to a non-HTTP address")
			}
			return nil
		},
	}
}

func refuseSpecialAddresses(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return errors.Errorf("artwork address %s is not allowed", host)
	}
	return nil
}

// get returns the image at source, fetching it unless a fresh copy (or a recent failure) is kept.
func (c *artworkCache) get(ctx context.Context, source string) ([]byte, string, error) {
	c.mu.Lock()
	entry, ok := c.entries[source]
	if ok && entry.expired(c.now()) {
		c.dropLocked(source)
		ok = false
	}
	if !ok {
		entry = &artworkEntry{ready: make(chan struct{})}
		c.entries[source] = entry
		go c.fill(source, entry)
	}
	c.mu.Unlock()

	select {
	case <-entry.ready:
		return entry.data, entry.contentType, entry.err
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
}

// expired is true only for a finished entry; an unfinished one is never dropped.
func (e *artworkEntry) expired(now time.Time) bool {
	select {
	case <-e.ready:
		return now.After(e.expires)
	default:
		return false
	}
}

// fill fetches source into entry. It runs on its own, so a caller that gives up does not cancel
// the fetch for the others waiting on it.
func (c *artworkCache) fill(source string, entry *artworkEntry) {
	data, contentType, err := c.fetch(source)
	c.mu.Lock()
	defer c.mu.Unlock()
	entry.data, entry.contentType, entry.err = data, contentType, err
	if err != nil {
		log.WithError(err).WithField("source", redactURLQueries(source)).Warn("admin: artwork not fetched")
		entry.expires = c.now().Add(artworkKeepFailure)
	} else {
		entry.expires = c.now().Add(artworkKeep)
		c.size += len(data)
		c.evictLocked(source)
	}
	close(entry.ready)
}

func (c *artworkCache) fetch(source string) ([]byte, string, error) {
	u, err := url.Parse(source)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "", errors.New("artwork source is not an http or https address")
	}
	ctx, cancel := context.WithTimeout(context.Background(), artworkTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "image/*")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", errors.Errorf("artwork source answered %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, artworkMaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > artworkMaxBytes {
		return nil, "", errors.New("artwork is larger than 5 MB")
	}
	// The type is read from the bytes, not from what the source claims.
	contentType := http.DetectContentType(data)
	if !artworkTypes[contentType] {
		return nil, "", errors.Errorf("artwork is %s, not an image Podsync serves", contentType)
	}
	return data, contentType, nil
}

// evictLocked drops finished entries other than keep, the one just added, until the cache fits.
// The entries being filled hold no data yet.
func (c *artworkCache) evictLocked(keep string) {
	for source, entry := range c.entries {
		if c.size <= artworkCacheBytes {
			return
		}
		if source != keep && len(entry.data) > 0 {
			c.dropLocked(source)
		}
	}
}

func (c *artworkCache) dropLocked(source string) {
	c.size -= len(c.entries[source].data)
	delete(c.entries, source)
}

// handleArtwork serves a feed's artwork: 404 when the feed has none, 503 when it could not be
// fetched. Either way the interface shows its placeholder.
func (s *Server) handleArtwork(w http.ResponseWriter, r *http.Request) {
	feedID := r.PathValue("id")
	runtimeFeed, ok := s.configuredFeed(feedID)
	if !ok {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "There is no feed " + strconv.Quote(feedID) + "."})
		return
	}
	source := artworkSource(runtimeFeed.Config.Custom.CoverArt, readStoredFeed(r.Context(), s.opts.DB, feedID))
	if source == "" {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "This feed has no artwork."})
		return
	}
	data, contentType, err := s.artwork.get(r.Context(), source)
	if err != nil {
		if r.Context().Err() != nil {
			return // the browser gave up
		}
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnavailable, Message: "The artwork could not be fetched."})
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

// configuredFeed finds a configured feed by ID.
func (s *Server) configuredFeed(feedID string) (FeedRuntime, bool) {
	for _, runtimeFeed := range s.opts.Runtime.Feeds() {
		if runtimeFeed.Config.ID == feedID {
			return runtimeFeed, true
		}
	}
	return FeedRuntime{}, false
}
