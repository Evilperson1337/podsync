package db

import (
	"context"

	"github.com/mxpv/podsync/pkg/model"
)

// Version identifies the on-disk schema layout, persisted alongside the data so a future release
// can detect and migrate an older store.
type Version int

// CurrentVersion is the schema version written by this build of Podsync.
const (
	CurrentVersion = 1
)

// Storage persists feeds and episodes and exposes the derived health and publication summaries
// consumed by the web and admin servers. Implementations must be safe for concurrent use: the
// scheduler runs multiple feed updates in parallel, each touching only its own feed's episodes, but
// the OPML publisher and /health endpoint read across all feeds concurrently with those updates.
type Storage interface {
	Close() error
	Version() (int, error)

	// AddFeed will:
	// - Insert or update feed info
	// - Append new episodes to the existing list of episodes (existing episodes are not overwritten!)
	AddFeed(ctx context.Context, feedID string, feed *model.Feed) error

	// GetFeed gets a feed by ID
	GetFeed(ctx context.Context, feedID string) (*model.Feed, error)

	// WalkFeeds iterates over feeds saved to database
	WalkFeeds(ctx context.Context, cb func(feed *model.Feed) error) error

	// DeleteFeed deletes feed and all related data from database
	DeleteFeed(ctx context.Context, feedID string) error

	// GetEpisode gets episode by identifier
	GetEpisode(ctx context.Context, feedID string, episodeID string) (*model.Episode, error)

	// UpdateEpisode updates episode fields
	UpdateEpisode(feedID string, episodeID string, cb func(episode *model.Episode) error) error

	// DeleteEpisode deletes an episode
	DeleteEpisode(feedID string, episodeID string) error

	// WalkEpisodes iterates over episodes that belong to the given feed ID
	WalkEpisodes(ctx context.Context, feedID string, cb func(episode *model.Episode) error) error

	// GetHealthSummary retrieves the persisted health summary cache.
	GetHealthSummary(ctx context.Context) (*model.HealthSummary, error)

	// SetHealthSummary stores a persisted health summary cache.
	SetHealthSummary(ctx context.Context, summary *model.HealthSummary) error

	// GetPublicationSummary retrieves persisted publication summary data.
	GetPublicationSummary(ctx context.Context) (*model.PublicationSummary, error)

	// SetPublicationSummary stores persisted publication summary data.
	SetPublicationSummary(ctx context.Context, summary *model.PublicationSummary) error
}
