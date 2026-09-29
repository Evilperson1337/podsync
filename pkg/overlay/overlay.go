package overlay

import (
	"context"
	"net/http"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// Provider enriches builder-produced feed metadata without changing media
// extraction ownership.
type Provider interface {
	Name() string
	Apply(ctx context.Context, cfg *feed.Config, result *model.Feed) error
}

// Manager runs a fixed set of Providers over a built feed in order. A nil *Manager is valid and
// Apply on it is a no-op, so callers don't need to special-case "no overlays configured".
type Manager struct {
	providers []Provider
}

// NewManager creates a Manager running providers in the given order. A nil entry in providers is
// skipped.
func NewManager(providers ...Provider) *Manager {
	return &Manager{providers: providers}
}

// NewDefaultManager creates the Manager Podsync uses in production: just RSSProvider. client is
// passed through to NewRSSProvider (nil selects its default timeout).
func NewDefaultManager(client *http.Client) *Manager {
	return NewManager(NewRSSProvider(client))
}

// Apply runs every configured provider over result in order. A provider error is logged and
// treated as non-fatal: overlays only enrich metadata already produced by the builder, so a failure
// here must never fail the feed update itself. Apply itself therefore always returns nil.
func (m *Manager) Apply(ctx context.Context, cfg *feed.Config, result *model.Feed) error {
	if m == nil {
		return nil
	}

	for _, provider := range m.providers {
		if provider == nil {
			continue
		}

		if err := provider.Apply(ctx, cfg, result); err != nil {
			log.WithError(err).WithFields(log.Fields{
				"feed_id":  cfg.ID,
				"provider": provider.Name(),
			}).Warn("metadata overlay provider failed; continuing with source metadata")
		}
	}

	return nil
}
