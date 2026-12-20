package main

import (
	"context"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/override"
	"github.com/mxpv/podsync/services/admin"
)

// overrideRuntime presents manual metadata to the admin UI without passing changed config to the
// scheduler or updater.
type overrideRuntime struct {
	admin.Runtime
	reader override.Reader
}

func (r overrideRuntime) Feeds() []admin.FeedRuntime {
	feeds := r.Runtime.Feeds()
	for i := range feeds {
		items, err := r.reader.ListOverrides(context.Background(), feeds[i].Config.ID)
		if err != nil {
			log.WithError(err).WithField("feed_id", feeds[i].Config.ID).Warn("failed to read metadata overrides")
			continue
		}
		_, feeds[i].Config = override.NewSet(items).Apply(nil, feeds[i].Config)
	}
	return feeds
}
