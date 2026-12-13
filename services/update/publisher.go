package update

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/override"
)

// PublicationService renders and publishes a feed's XML or the combined OPML to storage, and
// records a best-effort diagnostic summary of the last publications in db. Create one with
// NewPublicationService.
type PublicationService struct {
	db        db.Storage
	fs        fs.Storage
	publisher *fs.Publisher
	feedsMu   sync.RWMutex
	feeds     map[string]*feed.Config
	hostname  string
	overrides override.Reader
	policies  EpisodePolicies
}

// SetFeeds replaces the feeds included in OPML, e.g. after a configuration reload.
func (p *PublicationService) SetFeeds(feeds map[string]*feed.Config) {
	p.feedsMu.Lock()
	defer p.feedsMu.Unlock()
	p.feeds = feeds
}

func (p *PublicationService) currentFeeds() map[string]*feed.Config {
	p.feedsMu.RLock()
	defer p.feedsMu.RUnlock()
	return p.feeds
}

// NewPublicationService builds a PublicationService that publishes to storage and reads feed
// state from database, using feeds (see SetFeeds) as the initial OPML feed list.
func NewPublicationService(database db.Storage, storage fs.Storage, feeds map[string]*feed.Config, hostname string) *PublicationService {
	return &PublicationService{db: database, fs: storage, publisher: fs.NewPublisher(storage), feeds: feeds, hostname: hostname}
}

// SetOverrides enables the manual metadata layer for publication.
func (p *PublicationService) SetOverrides(reader override.Reader) { p.overrides = reader }

// PublishFeedXML renders feedConfig's current episodes to iTunes-compatible RSS and publishes it to
// storage, then marks every publishable episode as model.EpisodePublished. Episode status is only
// updated after a successful publish, so a failed upload leaves episodes eligible to be retried.
func (p *PublicationService) PublishFeedXML(ctx context.Context, feedConfig *feed.Config) error {
	return p.publishFeedXML(ctx, feedConfig, "")
}

// PublishEpisodeXML rebuilds the feed after an episode action, marking only that episode published.
func (p *PublicationService) PublishEpisodeXML(ctx context.Context, feedConfig *feed.Config, episodeID string) error {
	if episodeID == "" {
		return errors.New("an episode ID is required for episode publication")
	}
	return p.publishFeedXML(ctx, feedConfig, episodeID)
}

func (p *PublicationService) publishFeedXML(ctx context.Context, feedConfig *feed.Config, episodeID string) error {
	f, err := p.db.GetFeed(ctx, feedConfig.ID)
	if err != nil {
		return err
	}
	var policies map[string]mgmtstore.EpisodePolicy
	if p.policies != nil {
		policies, err = p.policies.EpisodePolicies(ctx, feedConfig.ID)
		if err != nil {
			return err
		}
		visible := make([]*model.Episode, 0, len(f.Episodes))
		for _, episode := range f.Episodes {
			if !policies[episode.ID].Unpublished {
				visible = append(visible, episode)
			}
		}
		f.Episodes = visible
	}
	if p.overrides != nil {
		items, err := p.overrides.ListOverrides(ctx, feedConfig.ID)
		if err != nil {
			return err
		}
		f, feedConfig = override.NewSet(items).Apply(f, feedConfig)
	}

	logger := loggerWithExecution(ctx, log.Fields{"feed_id": feedConfig.ID})
	logger.Debug("building iTunes podcast feed")
	podcast, err := feed.Build(ctx, f, feedConfig, p.hostname)
	if err != nil {
		return err
	}
	xmlText, err := feed.RenderXML(podcast, f.Episodes)
	if err != nil {
		return err
	}

	reader := bytes.NewReader([]byte(xmlText))
	xmlName := fmt.Sprintf("%s.xml", feedConfig.ID)
	if _, err := p.publisher.Publish(ctx, xmlName, reader, fs.PublishOptions{MinSize: 1}); err != nil {
		return errors.Wrap(err, "failed to upload new XML feed")
	}
	metricPublicationXMLBuilds.Add(1)
	if summary, err := p.readPublicationSummary(ctx); err == nil {
		summary.LastXMLBuildAt = time.Now().UTC()
		summary.LastXMLFeedID = feedConfig.ID
		summary.XMLBuildCount++
		summary.LastPublicationAt = summary.LastXMLBuildAt
		summary.LastPublicationType = "xml"
		logger.WithFields(log.Fields{"xml_build_count": summary.XMLBuildCount, "last_xml_feed_id": summary.LastXMLFeedID}).Info("persisting publication summary after xml build")
		// The summary is a diagnostic cache; a write failure must not fail an otherwise
		// successful XML publish, but it's still worth surfacing.
		if err := p.db.SetPublicationSummary(ctx, summary); err != nil {
			logger.WithError(err).Warn("failed to persist publication summary after xml build")
		}
	}

	if err := p.db.WalkEpisodes(ctx, feedConfig.ID, func(episode *model.Episode) error {
		if policies[episode.ID].Unpublished {
			return nil
		}
		if episodeID != "" && episode.ID != episodeID {
			return nil
		}
		if !model.IsEpisodePublishable(episode.Status) {
			return nil
		}
		return p.db.UpdateEpisode(feedConfig.ID, episode.ID, func(existing *model.Episode) error {
			existing.Status = model.EpisodePublished
			return nil
		})
	}); err != nil {
		return err
	}

	return nil
}

// PublishOPML builds an OPML document listing the feeds set via SetFeeds (or the constructor) and
// publishes it to storage under the fixed name "podsync.opml".
func (p *PublicationService) PublishOPML(ctx context.Context) error {
	logger := loggerWithExecution(ctx, log.Fields{})
	logger.Debug("building podcast OPML")
	opmlText, err := feed.BuildOPML(ctx, p.currentFeeds(), p.readStorage(), p.hostname)
	if err != nil {
		return err
	}
	reader := bytes.NewReader([]byte(opmlText))
	xmlName := fmt.Sprintf("%s.opml", "podsync")
	if _, err := p.publisher.Publish(ctx, xmlName, reader, fs.PublishOptions{MinSize: 1}); err != nil {
		return errors.Wrap(err, "failed to upload OPML")
	}
	metricPublicationOPMLBuilds.Add(1)
	if summary, err := p.readPublicationSummary(ctx); err == nil {
		summary.LastOPMLBuildAt = time.Now().UTC()
		summary.OPMLBuildCount++
		summary.LastPublicationAt = summary.LastOPMLBuildAt
		summary.LastPublicationType = "opml"
		logger.WithFields(log.Fields{"opml_build_count": summary.OPMLBuildCount}).Info("persisting publication summary after opml build")
		// See the equivalent comment in PublishFeedXML: this is a best-effort diagnostic write.
		if err := p.db.SetPublicationSummary(ctx, summary); err != nil {
			logger.WithError(err).Warn("failed to persist publication summary after opml build")
		}
	}
	return nil
}

func (p *PublicationService) readStorage() db.Storage {
	if p.overrides != nil {
		return override.ReadStorage{Storage: p.db, Overrides: p.overrides}
	}
	return p.db
}

func (p *PublicationService) readPublicationSummary(ctx context.Context) (*model.PublicationSummary, error) {
	summary, err := p.db.GetPublicationSummary(ctx)
	if err == nil {
		loggerWithExecution(ctx, log.Fields{
			"xml_build_count":     summary.XMLBuildCount,
			"opml_build_count":    summary.OPMLBuildCount,
			"last_publication_at": summary.LastPublicationAt,
		}).Debug("loaded persisted publication summary")
		return summary, nil
	}
	if errors.Is(err, model.ErrNotFound) {
		loggerWithExecution(ctx, log.Fields{}).Debug("publication summary not found; initializing empty summary")
		return &model.PublicationSummary{}, nil
	}
	return nil, err
}
