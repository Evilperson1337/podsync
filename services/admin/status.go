package admin

import (
	"context"
	"errors"
	"sort"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/builder"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

// FeedRuntime is a configured feed with its current schedule.
type FeedRuntime struct {
	Config      *feed.Config
	Schedule    string
	Retired     bool
	Paused      bool
	Archived    bool
	Unpublished bool
	// NextRun is zero when the feed is not scheduled.
	NextRun time.Time
	// RSSURL is the public address of the feed's RSS document, or empty when it is not known.
	RSSURL string
}

// Stopped reports whether the feed's lifecycle stops scheduled updates.
func (r FeedRuntime) Stopped() bool { return r.Retired || r.Paused || r.Archived }

// ErrFeedNotFound means a request named a feed that is not configured.
var ErrFeedNotFound = errors.New("feed not found")

// ErrFeedRetired means a configured feed is kept for subscribers but cannot update.
var ErrFeedRetired = errors.New("feed is retired")

// ErrRestoreInProgress means a restore gate is active, so updates and downloads are paused.
var ErrRestoreInProgress = errors.New("a restore is in progress")

// Runtime exposes the running configuration to the admin interface. It reflects reloads.
type Runtime interface {
	Feeds() []FeedRuntime
	// UpdateNow queues an immediate update of a feed and tells watch how it goes. It returns false
	// when an update of that feed is already queued or running (watch then follows that update),
	// and ErrFeedNotFound for an unknown feed.
	UpdateNow(feedID string, watch update.RunWatcher) (bool, error)
	// RumbleSession reports the configured Rumble session and the last check of it.
	RumbleSession() RumbleSession
}

// Status is the dashboard payload.
type Status struct {
	GeneratedAt time.Time    `json:"generated_at"`
	Version     string       `json:"version"`
	ConfigPath  string       `json:"config_path"`
	Feeds       []FeedStatus `json:"feeds"`
	// Rumble is nil when there is no Rumble session and no Rumble feed.
	Rumble *RumbleSessionStatus `json:"rumble,omitempty"`
}

// FeedStatus summarizes one feed for the dashboard.
type FeedStatus struct {
	ID             string                `json:"id"`
	Retired        bool                  `json:"retired"`
	Paused         bool                  `json:"paused"`
	Archived       bool                  `json:"archived"`
	Unpublished    bool                  `json:"unpublished"`
	URL            string                `json:"url"`
	Title          string                `json:"title,omitempty"`
	Format         string                `json:"format"`
	Schedule       string                `json:"schedule"`
	NextRun        *time.Time            `json:"next_run,omitempty"`
	LastSuccessAt  *time.Time            `json:"last_success_at,omitempty"`
	LastFailureAt  *time.Time            `json:"last_failure_at,omitempty"`
	LastFailure    string                `json:"last_failure,omitempty"`
	Synced         bool                  `json:"synced"`
	Episodes       map[string]int        `json:"episodes"`
	Audiobookshelf *AudiobookshelfStatus `json:"audiobookshelf,omitempty"`
	// PremiumSkipped counts episodes waiting on an entitled session (reason entitlement_required).
	PremiumSkipped int `json:"premium_skipped,omitempty"`
}

// AudiobookshelfStatus summarizes a feed's Audiobookshelf export.
type AudiobookshelfStatus struct {
	Directory string `json:"directory"`
	// Linked counts episodes with a recorded Audiobookshelf hardlink.
	Linked int `json:"linked"`
}

func buildStatus(ctx context.Context, database db.Storage, runtime Runtime) Status {
	feeds := runtime.Feeds()
	sort.Slice(feeds, func(i, j int) bool { return feeds[i].Config.ID < feeds[j].Config.ID })

	status := Status{GeneratedAt: time.Now().UTC(), Feeds: make([]FeedStatus, 0, len(feeds))}
	hasRumbleFeeds := false
	for _, runtimeFeed := range feeds {
		status.Feeds = append(status.Feeds, buildFeedStatus(ctx, database, runtimeFeed))
		if info, err := builder.ParseURL(runtimeFeed.Config.URL); err == nil && info.Provider == model.ProviderRumble {
			hasRumbleFeeds = true
		}
	}
	status.Rumble = buildRumbleSessionStatus(runtime.RumbleSession(), hasRumbleFeeds, time.Now())
	if status.Rumble != nil {
		status.Rumble.Message = redactURLQueries(status.Rumble.Message)
	}
	return status
}

func buildFeedStatus(ctx context.Context, database db.Storage, runtimeFeed FeedRuntime) FeedStatus {
	return feedStatus(runtimeFeed, readStoredFeed(ctx, database, runtimeFeed.Config.ID))
}

// readStoredFeed returns what the last update stored for a feed, or nil when it never synced or
// cannot be read.
func readStoredFeed(ctx context.Context, database db.Storage, feedID string) *model.Feed {
	stored, err := database.GetFeed(ctx, feedID)
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) {
			log.WithError(err).WithField("feed_id", feedID).Warn("admin status: failed to read feed")
		}
		return nil
	}
	return stored
}

// feedStatus summarizes a configured feed and what was stored for it (nil when nothing was).
func feedStatus(runtimeFeed FeedRuntime, stored *model.Feed) FeedStatus {
	cfg := runtimeFeed.Config
	status := FeedStatus{
		ID:          cfg.ID,
		Retired:     runtimeFeed.Retired,
		Paused:      runtimeFeed.Paused,
		Archived:    runtimeFeed.Archived,
		Unpublished: runtimeFeed.Unpublished,
		URL:         redactURLQueries(cfg.URL),
		Format:      string(cfg.Format),
		Schedule:    runtimeFeed.Schedule,
		NextRun:     timePtr(runtimeFeed.NextRun),
		Episodes:    map[string]int{},
	}
	if cfg.Audiobookshelf.Enabled {
		status.Audiobookshelf = &AudiobookshelfStatus{Directory: cfg.Audiobookshelf.Directory}
	}
	if stored == nil {
		return status
	}
	status.Synced = true
	status.Title = stored.Title
	status.LastSuccessAt = timePtr(stored.LastSuccessAt)
	status.LastFailureAt = timePtr(stored.LastFailureAt)
	status.LastFailure = redactURLQueries(stored.LastFailure)
	for _, episode := range stored.Episodes {
		status.Episodes[string(episode.Status)]++
		if status.Audiobookshelf != nil && episode.AudiobookshelfLink != nil {
			status.Audiobookshelf.Linked++
		}
		// The reason is the latest decision; an episode that errored earlier keeps its error status.
		if episode.ReasonCode == model.ReasonEntitlementRequired && !model.IsEpisodePublishable(episode.Status) && episode.Status != model.EpisodeCleaned {
			status.PremiumSkipped++
		}
	}
	return status
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
