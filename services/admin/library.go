package admin

import (
	"hash/fnv"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mxpv/podsync/pkg/builder"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/redact"
)

// Library is the payload of GET /api/v1/library: every configured feed as the Library shows it.
type Library struct {
	Feeds []LibraryFeed `json:"feeds"`
}

// LibraryFeed is one feed in the Library.
type LibraryFeed struct {
	ID          string `json:"id"`
	Retired     bool   `json:"retired"`
	Paused      bool   `json:"paused"`
	Archived    bool   `json:"archived"`
	Unpublished bool   `json:"unpublished"`
	// Title is the configured title, else the one the source reported, else the ID.
	Title    string `json:"title"`
	Author   string `json:"author,omitempty"`
	Category string `json:"category,omitempty"`
	// URL is the source address from the configuration.
	URL string `json:"url"`
	// Provider is where the media comes from (youtube, vimeo, soundcloud, twitch or rumble), or
	// empty when Podsync does not recognise the URL.
	Provider      string         `json:"provider,omitempty"`
	Format        string         `json:"format"`
	Schedule      string         `json:"schedule"`
	NextRun       *time.Time     `json:"next_run,omitempty"`
	LastSuccessAt *time.Time     `json:"last_success_at,omitempty"`
	LastFailureAt *time.Time     `json:"last_failure_at,omitempty"`
	LastFailure   string         `json:"last_failure,omitempty"`
	Episodes      map[string]int `json:"episodes"`
	// ArtworkURL is the same-origin address of the feed's artwork, or empty when it has none.
	ArtworkURL string `json:"artwork_url,omitempty"`
	// RSSURL is the public address of the feed's RSS document, for a podcast app to subscribe to.
	RSSURL string `json:"rss_url,omitempty"`
	// Audiobookshelf is the feed's Audiobookshelf export, or nil when it has none.
	Audiobookshelf *AudiobookshelfStatus `json:"audiobookshelf,omitempty"`
	// PremiumSkipped counts episodes waiting on an entitled session.
	PremiumSkipped int `json:"premium_skipped,omitempty"`
}

func (s *Server) handleLibrary(w http.ResponseWriter, r *http.Request) {
	feeds := s.opts.Runtime.Feeds()
	sort.Slice(feeds, func(i, j int) bool { return feeds[i].Config.ID < feeds[j].Config.ID })
	library := Library{Feeds: make([]LibraryFeed, 0, len(feeds))}
	for _, runtimeFeed := range feeds {
		library.Feeds = append(library.Feeds, libraryFeed(runtimeFeed, readStoredFeed(r.Context(), s.opts.DB, runtimeFeed.Config.ID)))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, library)
}

func libraryFeed(runtimeFeed FeedRuntime, stored *model.Feed) LibraryFeed {
	cfg := runtimeFeed.Config
	status := feedStatus(runtimeFeed, stored)
	feed := LibraryFeed{
		ID:             cfg.ID,
		Retired:        status.Retired,
		Paused:         status.Paused,
		Archived:       status.Archived,
		Unpublished:    status.Unpublished,
		Title:          firstNonEmpty(cfg.Custom.Title, status.Title, cfg.ID),
		Author:         cfg.Custom.Author,
		Category:       cfg.Custom.Category,
		URL:            cfg.URL,
		Format:         status.Format,
		Schedule:       status.Schedule,
		NextRun:        status.NextRun,
		LastSuccessAt:  status.LastSuccessAt,
		LastFailureAt:  status.LastFailureAt,
		LastFailure:    redactURLQueries(status.LastFailure),
		Episodes:       status.Episodes,
		RSSURL:         runtimeFeed.RSSURL,
		Audiobookshelf: status.Audiobookshelf,
		PremiumSkipped: status.PremiumSkipped,
	}
	if info, err := builder.ParseURL(cfg.URL); err == nil {
		feed.Provider = string(info.Provider)
	}
	if stored != nil && feed.Author == "" {
		feed.Author = stored.Author
	}
	if source := artworkSource(cfg.Custom.CoverArt, stored); source != "" {
		feed.ArtworkURL = artworkPath(cfg.ID, source)
	}
	return feed
}

// artworkSource is the address of a feed's artwork: the configured cover_art, else the image the
// source reported at the last update.
func artworkSource(coverArt string, stored *model.Feed) string {
	if coverArt = strings.TrimSpace(coverArt); coverArt != "" {
		return coverArt
	}
	if stored != nil {
		return strings.TrimSpace(stored.CoverArt)
	}
	return ""
}

// artworkPath is the artwork route for a feed. The version names the source, so a browser that
// cached the old image fetches the new one when cover_art changes.
func artworkPath(feedID, source string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(source))
	return "/api/v1/feeds/" + url.PathEscape(feedID) + "/artwork?v=" + strconv.FormatUint(uint64(h.Sum32()), 36)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// A failed update's error can quote a request URL with an API key in its query, so the Library
// shows text with URL queries and secret-like values redacted.
func redactURLQueries(text string) string {
	return redact.Text(text)
}
