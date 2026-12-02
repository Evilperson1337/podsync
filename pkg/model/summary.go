package model

import "time"

// HealthSummary is the persisted cache of the last computed /health result (see services/web),
// avoiding a full WalkFeeds/WalkEpisodes scan on every request.
type HealthSummary struct {
	Status            string         `json:"status"`
	Timestamp         time.Time      `json:"timestamp"`
	FailedEpisodes    int            `json:"failed_episodes,omitempty"`
	FailureCategories map[string]int `json:"failure_categories,omitempty"`
	Message           string         `json:"message,omitempty"`
	ComputedAt        time.Time      `json:"computed_at"`
}

// PublicationSummary is a diagnostic record of the most recent feed XML and OPML publications (see
// services/update.PublicationService), persisted for the admin dashboard.
type PublicationSummary struct {
	LastXMLBuildAt      time.Time `json:"last_xml_build_at,omitempty"`
	LastXMLFeedID       string    `json:"last_xml_feed_id,omitempty"`
	XMLBuildCount       int       `json:"xml_build_count,omitempty"`
	LastOPMLBuildAt     time.Time `json:"last_opml_build_at,omitempty"`
	OPMLBuildCount      int       `json:"opml_build_count,omitempty"`
	LastPublicationAt   time.Time `json:"last_publication_at,omitempty"`
	LastPublicationType string    `json:"last_publication_type,omitempty"`
}
