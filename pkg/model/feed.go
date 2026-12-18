package model

import (
	"time"
)

// Quality to use when downloading episodes
type Quality string

// The supported Quality values.
const (
	QualityHigh = Quality("high")
	QualityLow  = Quality("low")
)

// Format to convert episode when downloading episodes
type Format string

// The supported Format values.
const (
	FormatAudio  = Format("audio")
	FormatVideo  = Format("video")
	FormatCustom = Format("custom")
)

// Playlist sorting style
type Sorting string

// The supported Sorting values.
const (
	SortingDesc = Sorting("desc")
	SortingAsc  = Sorting("asc")
)

// Episode is a single item of a Feed, persisted in the database and used both to drive the
// download pipeline (Status, LastError, RetryCount, ...) and to render the generated RSS/iTunes
// feed (Title, Description, Duration, ...).
type Episode struct {
	// ID of episode
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Subtitle        string            `json:"subtitle,omitempty"`
	Description     string            `json:"description"`
	Summary         string            `json:"summary,omitempty"`
	Thumbnail       string            `json:"thumbnail"`
	Link            string            `json:"link,omitempty"`
	Author          string            `json:"author,omitempty"`
	Keywords        string            `json:"keywords,omitempty"`
	Explicit        *bool             `json:"explicit,omitempty"`
	Duration        int64             `json:"duration"`
	VideoURL        string            `json:"video_url"`
	PubDate         time.Time         `json:"pub_date"`
	Size            int64             `json:"size"`
	Season          int               `json:"season,omitempty"`
	EpisodeNumber   int               `json:"episode_number,omitempty"`
	EpisodeType     string            `json:"episode_type,omitempty"`
	Order           string            `json:"order"`
	OrderSource     string            `json:"order_source,omitempty"`
	MetadataSource  string            `json:"metadata_source,omitempty"`
	Status          EpisodeStatus     `json:"status"` // Workflow status
	LastError       string            `json:"last_error,omitempty"`
	LastErrorAt     time.Time         `json:"last_error_at,omitempty"`
	RetryCount      int               `json:"retry_count,omitempty"`
	FailureCategory string            `json:"failure_category,omitempty"`
	ReasonCode      string            `json:"reason_code,omitempty"`
	Reason          string            `json:"reason,omitempty"`
	DecisionSource  string            `json:"decision_source,omitempty"`
	ProcessedAt     time.Time         `json:"processed_at,omitempty"`
	Diagnostics     map[string]string `json:"diagnostics,omitempty"`
	// AudiobookshelfLink records the Audiobookshelf hardlink Podsync created for this episode.
	AudiobookshelfLink *HardlinkRecord `json:"audiobookshelf_link,omitempty"`
	// AccessLevel is the content tier reported by the source, for providers that report one.
	AccessLevel AccessLevel `json:"access_level,omitempty"`
	// Trim records how the skip sources were applied the last time the episode's media was processed.
	Trim *TrimRecord `json:"trim,omitempty"`
}

// TrimSegment is one range a skip source reported for an episode, in seconds on the original
// recording's timeline.
type TrimSegment struct {
	// Source is "sponsorblock" or "signature".
	Source string `json:"source"`
	// Category is the SponsorBlock category or the signature file name.
	Category   string   `json:"category"`
	Start      float64  `json:"start"`
	End        float64  `json:"end"`
	Confidence *float64 `json:"confidence,omitempty"`
	// Removed reports that the range was part of the trim plan.
	Removed bool   `json:"removed"`
	Reason  string `json:"reason,omitempty"`
}

// TrimSource describes how one skip source ran when the media was processed.
type TrimSource struct {
	Source string `json:"source"`
	// State is "ok", "disabled", "unavailable" or "error".
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
	Found   int    `json:"found"`
	// Selected lists the SponsorBlock categories that were set to be removed, so a report can say
	// which of them were not found.
	Selected []string `json:"selected,omitempty"`
}

// TrimRecord is what the skip sources found when an episode's media was last processed and what was
// done about it, so the outcome can be reviewed later without re-running detection.
type TrimRecord struct {
	At time.Time `json:"at"`
	// OriginalSeconds is the recording's length before trimming; FinalSeconds after.
	OriginalSeconds float64 `json:"original_seconds"`
	FinalSeconds    float64 `json:"final_seconds"`
	// Applied reports that the published media was actually cut.
	Applied  bool          `json:"applied"`
	Sources  []TrimSource  `json:"sources,omitempty"`
	Segments []TrimSegment `json:"segments,omitempty"`
}

// AccessLevel is an episode's content tier as reported by its source. The empty value means the
// source did not say, which is the normal case for providers without paid tiers.
type AccessLevel string

// The AccessLevel values sources report.
const (
	AccessPublic  = AccessLevel("public")
	AccessPremium = AccessLevel("premium")
)

// HardlinkRecord identifies a hardlink Podsync created outside its own storage, so it can be
// verified as Podsync's own even after the Podsync source file is gone.
type HardlinkRecord struct {
	Path   string `json:"path"`
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
}

// Feed is a hosted podcast source: the provider link it was built from, its display metadata, and
// its Episodes. Feed and Episode records are stored separately in the database (see pkg/db); the
// Episodes slice is populated by WalkEpisodes and excluded from JSON persistence of Feed itself.
type Feed struct {
	ID              string     `json:"feed_id"`
	ItemID          string     `json:"item_id"`
	LinkType        Type       `json:"link_type"` // Either group, channel or user
	Provider        Provider   `json:"provider"`  // Youtube or Vimeo
	CreatedAt       time.Time  `json:"created_at"`
	LastAccess      time.Time  `json:"last_access"`
	ExpirationTime  time.Time  `json:"expiration_time"`
	Format          Format     `json:"format"`
	Quality         Quality    `json:"quality"`
	CoverArtQuality Quality    `json:"cover_art_quality"`
	PageSize        int        `json:"page_size"`
	CoverArt        string     `json:"cover_art"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	PubDate         time.Time  `json:"pub_date"`
	Author          string     `json:"author"`
	ItemURL         string     `json:"item_url"` // Platform specific URL
	Episodes        []*Episode `json:"-"`        // Array of episodes
	UpdatedAt       time.Time  `json:"updated_at"`
	LastSuccessAt   time.Time  `json:"last_success_at,omitempty"`
	LastFailureAt   time.Time  `json:"last_failure_at,omitempty"`
	LastFailure     string     `json:"last_failure,omitempty"`
	PlaylistSort    Sorting    `json:"playlist_sort"`
	PrivateFeed     bool       `json:"private_feed"`
	// ViewerPremiumAccess reports, for the build that produced this Feed, whether the source said
	// the viewer Podsync fetched as may play AccessPremium episodes. It describes the session, not
	// the feed, so it is not persisted.
	ViewerPremiumAccess bool `json:"-"`
	// SessionAttached reports whether that build's requests carried a configured provider session,
	// i.e. whether ViewerPremiumAccess says anything about the session. Not persisted.
	SessionAttached bool `json:"-"`
}

// EpisodeStatus is the workflow state of an episode as it moves from discovery through download,
// processing, and publication. See IsEpisodePublishable for which states are safe to include in a
// generated feed.
type EpisodeStatus string

// The EpisodeStatus values an episode can move through.
const (
	EpisodeNew         = EpisodeStatus("new")         // New episode received via API
	EpisodePlanned     = EpisodeStatus("planned")     // Selected for processing in the current run
	EpisodeDownloading = EpisodeStatus("downloading") // Download in progress
	EpisodeProcessing  = EpisodeStatus("processing")  // Local processing in progress
	EpisodeStored      = EpisodeStatus("stored")      // Media stored, not yet reflected in XML publication
	EpisodePublished   = EpisodeStatus("published")   // Media stored and included in generated XML
	EpisodeDownloaded  = EpisodeStatus("downloaded")  // Legacy persisted state treated as publishable
	EpisodeError       = EpisodeStatus("error")       // Could not download/process, will retry
	EpisodeCleaned     = EpisodeStatus("cleaned")     // Downloaded and later removed from disk due to update strategy
)

// Failure categories classify why an episode ended up in EpisodeError, for grouping in /health and
// the admin dashboard.
const (
	FailureCategoryProvider   = "provider"
	FailureCategoryNetwork    = "network"
	FailureCategoryProcessing = "processing"
	FailureCategoryStorage    = "storage"
	FailureCategoryHook       = "hook"
	FailureCategoryUnknown    = "unknown"
)

// Reason codes explain a per-episode inclusion/exclusion decision (Episode.ReasonCode) for the
// admin UI, logs, and troubleshooting. They are stored as plain strings rather than a typed
// enumeration because new reasons are added over time as filters and failure modes are added.
const (
	ReasonAlreadyDownloaded       = "already_downloaded"
	ReasonAlreadyInFeed           = "already_in_feed"
	ReasonMatchingGUIDExists      = "matching_guid_exists"
	ReasonMissingMediaURL         = "missing_media_url"
	ReasonSourceUnavailable       = "source_unavailable"
	ReasonDownloadFailed          = "download_failed"
	ReasonPartialDownload         = "partial_download"
	ReasonInvalidMetadata         = "invalid_metadata"
	ReasonDurationBelowMinimum    = "duration_below_minimum"
	ReasonDurationAboveMaximum    = "duration_above_maximum"
	ReasonExcludedByConfig        = "excluded_by_config"
	ReasonExcludedByPattern       = "excluded_by_pattern"
	ReasonDuplicateItem           = "duplicate_item"
	ReasonFilenameCollision       = "filename_collision"
	ReasonFeedGenerationFailed    = "feed_generation_failed"
	ReasonMediaProbeFailed        = "media_probe_failed"
	ReasonTranscodeFailed         = "transcode_failed"
	ReasonStorageWriteFailed      = "storage_write_failed"
	ReasonRecoveredInterruptedRun = "recovered_interrupted_run"
	ReasonEntitlementRequired     = "entitlement_required"
	ReasonAccessLevelUnknown      = "access_level_unknown"
	ReasonPageSizeLimit           = "page_size_limit"
	ReasonHookFailed              = "hook_failed"
)

// Decision sources record what made a per-episode decision (Episode.DecisionSource): an explicit
// feed setting, automatic detection, a cached prior result, or an error path.
const (
	DecisionSourceConfiguration = "configuration"
	DecisionSourceAutomatic     = "automatic_detection"
	DecisionSourceCache         = "cache_state"
	DecisionSourceError         = "error"
)

// IsEpisodePublishable reports whether an episode in status should be included in the generated
// feed: its media has been stored (or, for EpisodeDownloaded, was stored under the legacy status).
func IsEpisodePublishable(status EpisodeStatus) bool {
	switch status {
	case EpisodeStored, EpisodePublished, EpisodeDownloaded:
		return true
	default:
		return false
	}
}
