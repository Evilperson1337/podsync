package admin

import (
	"net/http"
	"sort"
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// ErrEpisodeNotFound means a request named an episode its feed does not have.
var ErrEpisodeNotFound = errors.New("episode not found")

// EpisodeDetails is one episode as Episode details shows it: the list's fields, the text and links
// the list leaves out, whether its media can be played from this server, and its neighbours in the
// feed, newest first.
type EpisodeDetails struct {
	EpisodeSummary
	Description string `json:"description"`
	Link        string `json:"link,omitempty"`
	// MediaAvailable is true when GET /api/feeds/{id}/episodes/{episode}/media would serve the file.
	MediaAvailable bool        `json:"media_available"`
	Newer          *EpisodeRef `json:"newer,omitempty"`
	Older          *EpisodeRef `json:"older,omitempty"`
	// Diagnostics is for administrators. A listener version of this route leaves it out.
	Diagnostics EpisodeDiagnostics `json:"diagnostics"`
}

// EpisodeRef names another episode of the same feed.
type EpisodeRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// EpisodeDiagnostics is what Podsync recorded about processing an episode. Text that can quote a
// request URL has the URL's query removed, since it can hold an API key.
type EpisodeDiagnostics struct {
	File            string            `json:"file"`
	LastError       string            `json:"last_error,omitempty"`
	LastErrorAt     *time.Time        `json:"last_error_at,omitempty"`
	RetryCount      int               `json:"retry_count,omitempty"`
	FailureCategory string            `json:"failure_category,omitempty"`
	Reason          string            `json:"reason,omitempty"`
	DecisionSource  string            `json:"decision_source,omitempty"`
	Details         map[string]string `json:"details,omitempty"`
	ProcessedAt     *time.Time        `json:"processed_at,omitempty"`
	MetadataSource  string            `json:"metadata_source,omitempty"`
	Audiobookshelf  string            `json:"audiobookshelf,omitempty"`
}

// handleEpisode returns one episode of a configured feed. 404 names whether the feed or the episode
// is missing.
func (s *Server) handleEpisode(w http.ResponseWriter, r *http.Request) {
	feedID, episodeID := r.PathValue("id"), r.PathValue("episode")
	feedConfig := s.feedConfig(feedID)
	if feedConfig == nil {
		writeError(w, http.StatusNotFound, errors.Wrapf(ErrFeedNotFound, "%q", feedID), nil, nil)
		return
	}
	stored, err := s.opts.DB.GetFeed(r.Context(), feedID)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err, nil, nil)
		return
	}
	var episodes []*model.Episode
	if stored != nil {
		episodes = stored.Episodes
	}
	sort.Slice(episodes, func(i, j int) bool {
		a, b := episodes[i], episodes[j]
		if !a.PubDate.Equal(b.PubDate) {
			return a.PubDate.After(b.PubDate)
		}
		return a.ID < b.ID
	})
	at := -1
	for i, episode := range episodes {
		if episode.ID == episodeID {
			at = i
			break
		}
	}
	if at < 0 {
		writeError(w, http.StatusNotFound, errors.Wrapf(ErrEpisodeNotFound, "%q in feed %q", episodeID, feedID), nil, nil)
		return
	}

	episode := episodes[at]
	details := EpisodeDetails{
		EpisodeSummary: EpisodeSummary{
			ID:          episode.ID,
			Title:       episode.Title,
			PubDate:     episode.PubDate,
			Duration:    episode.Duration,
			Size:        episode.Size,
			Status:      string(episode.Status),
			Downloaded:  model.IsEpisodePublishable(episode.Status),
			AccessLevel: string(episode.AccessLevel),
			ReasonCode:  episode.ReasonCode,
		},
		Description: firstNonEmpty(episode.Description, episode.Summary),
		Link:        episode.Link,
		Diagnostics: EpisodeDiagnostics{
			File:            feed.EpisodeName(feedConfig, episode),
			LastError:       redactURLQueries(episode.LastError),
			LastErrorAt:     optionalTime(episode.LastErrorAt),
			RetryCount:      episode.RetryCount,
			FailureCategory: episode.FailureCategory,
			Reason:          redactURLQueries(episode.Reason),
			DecisionSource:  episode.DecisionSource,
			ProcessedAt:     optionalTime(episode.ProcessedAt),
			MetadataSource:  episode.MetadataSource,
		},
	}
	if s.audio != nil {
		_, err := s.audio.EpisodeMediaPath(r.Context(), feedID, episodeID)
		details.MediaAvailable = err == nil
	}
	if at > 0 {
		details.Newer = &EpisodeRef{ID: episodes[at-1].ID, Title: episodes[at-1].Title}
	}
	if at+1 < len(episodes) {
		details.Older = &EpisodeRef{ID: episodes[at+1].ID, Title: episodes[at+1].Title}
	}
	if len(episode.Diagnostics) > 0 {
		details.Diagnostics.Details = make(map[string]string, len(episode.Diagnostics))
		for key, value := range episode.Diagnostics {
			details.Diagnostics.Details[key] = redactURLQueries(value)
		}
	}
	if episode.AudiobookshelfLink != nil {
		details.Diagnostics.Audiobookshelf = episode.AudiobookshelfLink.Path
	}
	writeJSON(w, details)
}

func (s *Server) feedConfig(feedID string) *feed.Config {
	for _, runtimeFeed := range s.opts.Runtime.Feeds() {
		if runtimeFeed.Config.ID == feedID {
			return runtimeFeed.Config
		}
	}
	return nil
}

func optionalTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}
