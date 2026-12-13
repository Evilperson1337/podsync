package signal

// Incident groups actionable events for one feed and type. An empty feed ID
// identifies a global event, such as low storage.
type Incident struct {
	ID          int64    `json:"id"`
	FeedID      string   `json:"feed_id,omitempty"`
	Type        Type     `json:"type"`
	Severity    Severity `json:"severity"`
	OpenedAt    string   `json:"opened_at"`
	LastAt      string   `json:"last_at"`
	EventCount  int      `json:"event_count"`
	ClosedAt    string   `json:"closed_at,omitempty"`
	CloseReason string   `json:"close_reason,omitempty"`
}

// OpensIncident is deliberately explicit. Informational recovery events stay
// in event history but do not create problems that an administrator must close.
func OpensIncident(kind Type) bool {
	switch kind {
	case UpdateFailed, FeedRetired, StorageNearlyFull:
		return true
	default:
		return false
	}
}
