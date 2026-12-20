package update

import (
	"context"
	"expvar"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/audiobookshelf"
	"github.com/mxpv/podsync/pkg/builder"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/overlay"
	"github.com/mxpv/podsync/pkg/override"
	"github.com/mxpv/podsync/pkg/redact"
	"github.com/mxpv/podsync/pkg/restoregate"
	"github.com/mxpv/podsync/pkg/ytdl"
)

var (
	metricPublicationXMLBuilds  = expvar.NewInt("publication_xml_builds_total")
	metricPublicationOPMLBuilds = expvar.NewInt("publication_opml_builds_total")
	metricReconciledEpisodes    = expvar.NewInt("reconciled_episodes_total")
	metricFeedRunSuccesses      = expvar.NewInt("feed_run_successes_total")
	metricFeedRunFailures       = expvar.NewInt("feed_run_failures_total")
	metricABSLinksCreated       = expvar.NewInt("audiobookshelf_links_created_total")
	metricABSExportFailures     = expvar.NewInt("audiobookshelf_export_failures_total")
	metricABSLinksRemoved       = expvar.NewInt("audiobookshelf_links_removed_total")
	metricABSMirroredDeletions  = expvar.NewInt("audiobookshelf_mirrored_deletions_total")
)

// Downloader is the subset of ytdl.YoutubeDl the update pipeline depends on, kept as an interface
// so a fake implementation can drive Manager in tests without invoking a real youtube-dl process.
type Downloader interface {
	Download(ctx context.Context, feedConfig *feed.Config, episode *model.Episode) (io.ReadCloser, error)
	PlaylistMetadata(ctx context.Context, url string) (metadata ytdl.PlaylistMetadata, err error)
}

// Manager owns the update pipeline for a set of configured feeds: discovering new episodes,
// downloading and processing their media, publishing the resulting RSS/OPML, and reconciling
// state left behind by an interrupted run. Create one with NewUpdater. Manager is safe for
// concurrent use across feeds (see Scheduler), and its configured feeds/keys can be swapped at
// runtime via SetFeeds/SetKeys to apply a configuration reload without restarting.
type Manager struct {
	hostname    string
	downloader  Downloader
	db          db.Storage
	fs          fs.Storage
	configMu    sync.RWMutex // guards feeds, keys and provider options, which change on configuration reload
	feeds       map[string]*feed.Config
	keys        map[model.Provider]feed.KeyProvider
	providerOpt builder.Options

	// feedLocks holds a *sync.Mutex per feed ID, so an update and an admin signature apply of the
	// same feed never write its episodes and XML at the same time.
	feedLocks sync.Map
	jobs      signatureJobs
	skipCache skipPreviewCache

	sessionMu        sync.Mutex
	rumbleSessionChk *RumbleSessionCheck
	sigDir           string
	overlay          *overlay.Manager
	buildFeed        func(ctx context.Context, cfg *feed.Config) (*model.Feed, error)
	opml             *OPMLPublisher
	publication      *PublicationService
	reviews          ReviewStore
	history          HistoryStore
	finishedJobs     FinishedJobStore
	policies         EpisodePolicies
	abs              *audiobookshelf.Exporter
	restoreGate      *restoregate.Gate
	lifecycle        FeedLifecycleReader
}

// SetRestoreGate installs the gate that pauses downloads, updates and hooks during a restore.
func (u *Manager) SetRestoreGate(gate *restoregate.Gate) {
	u.restoreGate = gate
}

func (u *Manager) restorePaused() bool {
	return u.restoreGate != nil && u.restoreGate.Active()
}

// FeedSyncSummary reports the outcome of one UpdateWithSummary run for a single feed: how many
// source items were seen, how many episodes were downloaded/reused/skipped/excluded/failed, and how
// long the run took. It is logged (see logFeedSyncSummary) and returned to callers such as the
// --headless run summary.
type FeedSyncSummary struct {
	FeedID              string
	FeedTitle           string
	SourceItemsFound    int
	NewItemsDiscovered  int
	AlreadyKnown        int
	Downloaded          int
	ReusedExistingMedia int
	Skipped             int
	Excluded            int
	Failed              int
	GeneratedFeedItems  int
	Duration            time.Duration
}

type feedDiscoverySummary struct {
	SourceItemsFound   int
	NewItemsDiscovered int
	AlreadyKnown       int
	FeedTitle          string
	// ViewerPremiumAccess is model.Feed.ViewerPremiumAccess from this run's build.
	ViewerPremiumAccess bool
}

type downloadSummary struct {
	Downloaded          int
	ReusedExistingMedia int
	Skipped             int
	Excluded            int
	Failed              int
}

// NewUpdater builds a Manager for feeds. signaturesRoot, combined with storage (when it is
// *fs.Local), determines where per-feed audio signature files are looked up (see
// ResolveSignaturesRoot); NewUpdater never returns an error itself today, but keeps an error return
// for forward compatibility with future validation.
func NewUpdater(
	feeds map[string]*feed.Config,
	keys map[model.Provider]feed.KeyProvider,
	hostname string,
	signaturesRoot string,
	downloader Downloader,
	db db.Storage,
	storage fs.Storage,
) (*Manager, error) {
	localDataDir := ""
	if localFS, ok := storage.(*fs.Local); ok {
		localDataDir = localFS.RootDir()
	}
	sigDir := ResolveSignaturesRoot(signaturesRoot, localDataDir)
	if sigDir != "" {
		log.WithFields(log.Fields{
			"signatures_root": sigDir,
			"signatures_dir":  filepath.Join(sigDir, "<feed_id>", "signatures"),
		}).Info("signature trim enabled")
	}
	manager := &Manager{
		hostname:    hostname,
		downloader:  downloader,
		db:          db,
		fs:          storage,
		feeds:       feeds,
		keys:        keys,
		sigDir:      sigDir,
		overlay:     overlay.NewDefaultManager(nil),
		publication: NewPublicationService(db, storage, feeds, hostname),
	}
	// Keys and provider options are read on every build so that a configuration reload takes effect.
	manager.buildFeed = func(ctx context.Context, cfg *feed.Config) (*model.Feed, error) {
		return defaultBuildFeed(ctx, cfg, manager.currentKeys(), manager.currentProviderOptions(), downloader)
	}
	return manager, nil
}

// SetFeeds replaces the configured feeds, e.g. after a configuration reload. Updates already
// running keep the feed configuration they started with.
func (u *Manager) SetFeeds(feeds map[string]*feed.Config) {
	u.configMu.Lock()
	u.feeds = feeds
	u.configMu.Unlock()
	u.publicationService().SetFeeds(feeds)
}

// SetOverrides makes publication use manual metadata without changing the synced layer.
func (u *Manager) SetOverrides(reader override.Reader) {
	u.publicationService().SetOverrides(reader)
}

// ReviewStore keeps proposed RSS values separate from synced episode metadata.
type ReviewStore interface {
	ReviewEnabled(context.Context, string) (bool, error)
	SaveReviewCandidates(context.Context, string, []string, []mgmtstore.Review) error
}

// SetReviewStore enables opt-in, per-feed metadata review during sync.
func (u *Manager) SetReviewStore(store ReviewStore) { u.reviews = store }

// RepublishMetadata publishes an approved or cleared review without another source sync.
func (u *Manager) RepublishMetadata(ctx context.Context, feedID string) error {
	unlock := u.lockFeed(feedID)
	defer unlock()
	cfg := u.currentFeeds()[feedID]
	if cfg == nil {
		return model.ErrNotFound
	}
	if err := u.buildXML(ctx, cfg); err != nil {
		return err
	}
	if cfg.OPML {
		return u.buildOPML(ctx)
	}
	return nil
}

// SetKeys replaces the API key providers, e.g. after a configuration reload.
func (u *Manager) SetKeys(keys map[model.Provider]feed.KeyProvider) {
	u.configMu.Lock()
	defer u.configMu.Unlock()
	u.keys = keys
}

// SetRumbleCookiesFile sets the Netscape cookie file holding the Rumble session used during
// discovery ("" for none), e.g. after a configuration reload. The file itself is re-read on every
// build, so replacing it needs no call here.
func (u *Manager) SetRumbleCookiesFile(path string) {
	u.configMu.Lock()
	changed := u.providerOpt.RumbleCookiesFile != path
	u.providerOpt.RumbleCookiesFile = path
	u.configMu.Unlock()
	if changed {
		// A check of a different file says nothing about this one.
		u.sessionMu.Lock()
		u.rumbleSessionChk = nil
		u.sessionMu.Unlock()
	}
}

// RumbleSessionCheck is what the most recent Rumble feed update made with the configured session
// learned about it. Rumble answers an expired session with ordinary signed-out pages, so whether
// it reported Premium access is the only evidence of whether the session still works.
type RumbleSessionCheck struct {
	CheckedAt     time.Time
	FeedID        string
	PremiumAccess bool
}

// LastRumbleSessionCheck returns the latest RumbleSessionCheck, or false when no Rumble update has
// used the currently configured session since startup. It is kept in memory only.
func (u *Manager) LastRumbleSessionCheck() (RumbleSessionCheck, bool) {
	u.sessionMu.Lock()
	defer u.sessionMu.Unlock()
	if u.rumbleSessionChk == nil {
		return RumbleSessionCheck{}, false
	}
	return *u.rumbleSessionChk, true
}

// observeSession records a RumbleSessionCheck from a build that used the session and listed
// episodes (an empty listing carries no per-viewer flag, so it proves nothing).
func (u *Manager) observeSession(feedID string, result *model.Feed) {
	if result.Provider != model.ProviderRumble || !result.SessionAttached || len(result.Episodes) == 0 {
		return
	}
	u.sessionMu.Lock()
	defer u.sessionMu.Unlock()
	u.rumbleSessionChk = &RumbleSessionCheck{CheckedAt: time.Now().UTC(), FeedID: feedID, PremiumAccess: result.ViewerPremiumAccess}
}

func (u *Manager) currentProviderOptions() builder.Options {
	u.configMu.RLock()
	defer u.configMu.RUnlock()
	return u.providerOpt
}

func (u *Manager) currentFeeds() map[string]*feed.Config {
	u.configMu.RLock()
	defer u.configMu.RUnlock()
	return u.feeds
}

func (u *Manager) currentKeys() map[model.Provider]feed.KeyProvider {
	u.configMu.RLock()
	defer u.configMu.RUnlock()
	return u.keys
}

func defaultBuildFeed(ctx context.Context, feedConfig *feed.Config, keys map[model.Provider]feed.KeyProvider, opts builder.Options, downloader Downloader) (*model.Feed, error) {
	info, err := builder.ParseURL(feedConfig.URL)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to parse URL: %s", redact.Text(feedConfig.URL))
	}

	keyProvider, ok := keys[info.Provider]
	if !ok {
		return nil, errors.Errorf("key provider %q not loaded", info.Provider)
	}

	provider, err := builder.New(ctx, info.Provider, keyProvider.Get(), downloader, opts)
	if err != nil {
		return nil, err
	}

	return provider.Build(ctx, feedConfig)
}

// SetOPMLPublisher wires an OPMLPublisher into the Manager so a feed update that needs to rebuild
// OPML (see shouldBuildOPML) debounces through it instead of rebuilding synchronously.
func (u *Manager) SetOPMLPublisher(publisher *OPMLPublisher) {
	u.opml = publisher
}

// SetAudiobookshelfExporter enables hardlink export for feeds that opt in via [feeds.ID.audiobookshelf].
func (u *Manager) SetAudiobookshelfExporter(exporter *audiobookshelf.Exporter) {
	u.abs = exporter
}

// SetLifecycleReader enables lifecycle gates for publication (unpublished exclusion and saved
// OPML preference) and automatic retention cleanup (archived feeds are skipped).
func (u *Manager) SetLifecycleReader(reader FeedLifecycleReader) {
	u.lifecycle = reader
	if u.publication != nil {
		u.publication.lifecycle = reader
	}
}

// Update runs one full update pass for feedConfig: reconcile, discover, download, clean up,
// publish. It is Scheduler's entry point per feed run. See UpdateWithSummary for the same
// operation with a FeedSyncSummary result.
func (u *Manager) Update(ctx context.Context, feedConfig *feed.Config) error {
	_, err := u.UpdateWithSummary(ctx, feedConfig)
	return err
}

// UpdateWithSummary is Update, additionally returning a FeedSyncSummary describing what happened.
// The summary is best-effort: it is populated incrementally as each stage completes, so a summary
// returned alongside an error may be partially filled in rather than zero-valued.
func (u *Manager) UpdateWithSummary(ctx context.Context, feedConfig *feed.Config) (summary *FeedSyncSummary, runErr error) {
	if u.restorePaused() {
		return nil, ErrRestorePaused
	}
	if executionIDFromContext(ctx) == "" {
		ctx, _ = withExecutionID(ctx, feedConfig.ID)
	}
	if u.history != nil {
		if err := u.history.AppendExecutionEvent(ctx, mgmtstore.ExecutionEvent{ExecutionID: executionIDFromContext(ctx), FeedID: feedConfig.ID, Event: "started"}); err != nil {
			return nil, errors.Wrap(err, "record feed run start")
		}
		defer func() {
			event := mgmtstore.ExecutionEvent{ExecutionID: executionIDFromContext(ctx), FeedID: feedConfig.ID, Event: "succeeded"}
			if runErr != nil {
				event.Event, event.Detail = "failed", "feed update failed"
			}
			if err := u.history.AppendExecutionEvent(context.WithoutCancel(ctx), event); err != nil {
				runErr = errors.Wrap(err, "record feed run outcome")
			}
		}()
	}
	logger := loggerWithExecution(ctx, log.Fields{
		"feed_id": feedConfig.ID,
		"format":  feedConfig.Format,
		"quality": feedConfig.Quality,
	})
	logger.Infof("-> updating %s", redact.Text(feedConfig.URL))

	unlock := u.lockFeed(feedConfig.ID)
	defer unlock()

	started := time.Now()
	summary = &FeedSyncSummary{FeedID: feedConfig.ID}
	if err := u.reconcileFeedState(ctx, feedConfig); err != nil {
		u.recordFeedRunFailure(ctx, feedConfig.ID, err)
		return summary, errors.Wrap(err, "reconcile failed")
	}
	discovery, err := u.updateFeed(ctx, feedConfig)
	if err != nil {
		u.recordFeedRunFailure(ctx, feedConfig.ID, err)
		return summary, errors.Wrap(err, "update failed")
	}
	summary.SourceItemsFound = discovery.SourceItemsFound
	summary.NewItemsDiscovered = discovery.NewItemsDiscovered
	summary.AlreadyKnown = discovery.AlreadyKnown
	summary.FeedTitle = discovery.FeedTitle

	// Fetch episodes for download
	episodesToDownload, err := u.fetchEpisodes(ctx, feedConfig, discovery.ViewerPremiumAccess)
	if err != nil {
		return summary, errors.Wrap(err, "fetch episodes failed")
	}
	downloads, err := u.downloadEpisodes(ctx, feedConfig, episodesToDownload)
	if err != nil {
		u.recordFeedRunFailure(ctx, feedConfig.ID, err)
		return summary, errors.Wrap(err, "download failed")
	}
	if downloads.Failed > 0 {
		u.recordFeedRunFailure(ctx, feedConfig.ID, errors.New("one or more episode downloads failed"))
	}
	summary.Downloaded = downloads.Downloaded
	summary.ReusedExistingMedia = downloads.ReusedExistingMedia
	summary.Skipped = downloads.Skipped
	summary.Excluded = downloads.Excluded
	summary.Failed = downloads.Failed

	if err := u.cleanup(ctx, feedConfig); err != nil {
		log.WithError(err).Error("cleanup failed")
	}
	u.reconcileAudiobookshelf(ctx, feedConfig)

	if err := u.buildXML(ctx, feedConfig); err != nil {
		u.recordFeedRunFailure(ctx, feedConfig.ID, err)
		return summary, errors.Wrap(err, "xml build failed")
	}
	summary.GeneratedFeedItems = u.countPublishableEpisodes(ctx, feedConfig.ID)

	if u.shouldBuildOPML(feedConfig) {
		if u.opml != nil {
			u.opml.Request(ctx)
		} else {
			if err := u.buildOPML(ctx); err != nil {
				u.recordFeedRunFailure(ctx, feedConfig.ID, err)
				return summary, errors.Wrap(err, "opml build failed")
			}
		}
	}

	elapsed := time.Since(started)
	summary.Duration = elapsed
	u.recordFeedRunSuccess(ctx, feedConfig.ID)
	logFeedSyncSummary(logger, summary)
	return summary, nil
}

// recordFeedRunSuccess persists that a feed run completed without a pipeline-level error, clearing
// any stale failure state once no episode is left in an error state. This is diagnostic bookkeeping
// consumed by /health and the admin dashboard: a failure here is logged and swallowed rather than
// propagated, since it must never turn an otherwise-successful feed run into a failed one.
func (u *Manager) recordFeedRunSuccess(ctx context.Context, feedID string) {
	logger := loggerWithExecution(ctx, log.Fields{"feed_id": feedID})
	feedModel, err := u.db.GetFeed(ctx, feedID)
	if err != nil {
		logger.WithError(err).Warn("failed to record feed run success: could not load feed")
		return
	}
	feedModel.LastSuccessAt = time.Now().UTC()
	hasErroredEpisodes, err := u.feedHasErroredEpisodes(ctx, feedID)
	if err != nil {
		logger.WithError(err).Warn("failed to record feed run success: could not check episode errors")
		return
	}
	metricFeedRunSuccesses.Add(1)
	if !hasErroredEpisodes {
		feedModel.LastFailureAt = time.Time{}
		feedModel.LastFailure = ""
	}
	if err := u.db.AddFeed(ctx, feedID, feedModel); err != nil {
		logger.WithError(err).Warn("failed to persist feed run success")
	}
}

// recordFeedRunFailure is the failure counterpart of recordFeedRunSuccess; see its comment for why
// persistence errors here are logged rather than returned.
func (u *Manager) recordFeedRunFailure(ctx context.Context, feedID string, runErr error) {
	logger := loggerWithExecution(ctx, log.Fields{"feed_id": feedID})
	feedModel, err := u.db.GetFeed(ctx, feedID)
	if err != nil {
		logger.WithError(err).Warn("failed to record feed run failure: could not load feed")
		return
	}
	feedModel.LastFailureAt = time.Now().UTC()
	if runErr != nil {
		feedModel.LastFailure = redact.Text(runErr.Error())
	}
	metricFeedRunFailures.Add(1)
	if err := u.db.AddFeed(ctx, feedID, feedModel); err != nil {
		logger.WithError(err).Warn("failed to persist feed run failure")
	}
}

func (u *Manager) feedHasErroredEpisodes(ctx context.Context, feedID string) (bool, error) {
	hasFailure := false
	err := u.db.WalkEpisodes(ctx, feedID, func(episode *model.Episode) error {
		if episode.Status == model.EpisodeError {
			hasFailure = true
		}
		return nil
	})
	return hasFailure, err
}

func (u *Manager) shouldBuildOPML(feedConfig *feed.Config) bool {
	if feedConfig != nil && feedConfig.OPML {
		return true
	}
	for _, cfg := range u.currentFeeds() {
		if cfg != nil && cfg.OPML {
			return false
		}
	}
	return true
}

// updateFeed pulls API for new episodes and saves them to database
func (u *Manager) updateFeed(ctx context.Context, feedConfig *feed.Config) (feedDiscoverySummary, error) {
	logger := loggerWithExecution(ctx, log.Fields{"feed_id": feedConfig.ID})
	logger.Debug("building feed")
	result, err := u.buildFeed(ctx, feedConfig)
	if err != nil {
		return feedDiscoverySummary{}, err
	}
	discovery := feedDiscoverySummary{SourceItemsFound: len(result.Episodes), FeedTitle: result.Title, ViewerPremiumAccess: result.ViewerPremiumAccess}
	u.observeSession(feedConfig.ID, result)

	logger.WithFields(log.Fields{"episodes": len(result.Episodes), "title": result.Title}).Debug("received episodes from builder")

	reviewEnabled := false
	if u.reviews != nil {
		reviewEnabled, err = u.reviews.ReviewEnabled(ctx, feedConfig.ID)
		if err != nil {
			return discovery, err
		}
	}
	var source map[string]metadataFields
	if reviewEnabled {
		source = snapshotMetadata(result.Episodes)
	}
	if err := u.overlay.Apply(ctx, feedConfig, result); err != nil {
		return discovery, err
	}
	var candidates []mgmtstore.Review
	var matched []string
	if reviewEnabled {
		matched, candidates = reviewCandidates(feedConfig.ID, source, result.Episodes)
	}

	episodeSet := make(map[string]struct{})
	knownEpisodes := make(map[string]*model.Episode)
	if err := u.db.WalkEpisodes(ctx, feedConfig.ID, func(episode *model.Episode) error {
		knownEpisodes[episode.ID] = episode
		if !model.IsEpisodePublishable(episode.Status) && episode.Status != model.EpisodeCleaned {
			episodeSet[episode.ID] = struct{}{}
		}
		return nil
	}); err != nil {
		return discovery, err
	}

	seen := make(map[string]struct{})
	for _, episode := range result.Episodes {
		if episode == nil {
			continue
		}
		if _, ok := seen[episode.ID]; ok {
			logger.WithFields(log.Fields{"episode_id": episode.ID, "title": episode.Title, "reason": model.ReasonDuplicateItem}).Debug("duplicate source item found")
			continue
		}
		seen[episode.ID] = struct{}{}
		if existing, ok := knownEpisodes[episode.ID]; ok {
			discovery.AlreadyKnown++
			logger.WithFields(itemLogFields(feedConfig, existing, model.ReasonMatchingGUIDExists, "matching source GUID already exists in cache", model.DecisionSourceCache)).Debug("Already known item")
		} else {
			discovery.NewItemsDiscovered++
			logger.WithFields(itemLogFields(feedConfig, episode, "discovered", "new source item discovered", model.DecisionSourceAutomatic)).Debug("Discovered item")
		}
	}

	if err := u.db.AddFeed(ctx, feedConfig.ID, result); err != nil {
		return discovery, err
	}

	if err := u.syncEpisodeMetadata(feedConfig.ID, result.Episodes); err != nil {
		return discovery, err
	}
	if len(matched) > 0 {
		if err := u.reviews.SaveReviewCandidates(ctx, feedConfig.ID, matched, candidates); err != nil {
			return discovery, err
		}
	}

	for _, episode := range result.Episodes {
		delete(episodeSet, episode.ID)
	}

	// removing episodes that are no longer available in the feed and not downloaded or cleaned
	for id := range episodeSet {
		logger.WithField("episode_id", id).Info("Episode is no longer present in the source feed and has no downloaded media; removing it from Podsync's pending cache")
		err := u.db.DeleteEpisode(feedConfig.ID, id)
		if err != nil {
			return discovery, err
		}
	}

	logger.Debug("successfully saved updates to storage")
	return discovery, nil
}

func (u *Manager) syncEpisodeMetadata(feedID string, episodes []*model.Episode) error {
	for _, episode := range episodes {
		if episode == nil || episode.ID == "" {
			continue
		}
		err := u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
			retroactiveOverlay := existing.MetadataSource != episode.MetadataSource && episode.MetadataSource == "rss"

			existing.Title = episode.Title
			existing.Description = episode.Description
			existing.Thumbnail = episode.Thumbnail
			existing.VideoURL = episode.VideoURL
			existing.Link = episode.Link
			existing.Author = episode.Author
			existing.Explicit = episode.Explicit
			existing.Order = episode.Order
			existing.OrderSource = episode.OrderSource
			existing.MetadataSource = episode.MetadataSource
			// Tiers change over time (e.g. early-access Premium later made public), so always
			// take the source's current value.
			existing.AccessLevel = episode.AccessLevel
			if !episode.PubDate.IsZero() {
				existing.PubDate = episode.PubDate
			}
			if existing.Duration <= 0 && episode.Duration > 0 {
				existing.Duration = episode.Duration
			}

			if retroactiveOverlay {
				log.WithFields(log.Fields{
					"feed_id":    feedID,
					"episode_id": episode.ID,
					"overlay":    episode.MetadataSource,
				}).Info("retroactive metadata update applied to existing episode")
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// fetchEpisodes walks the feed's known episodes and selects the ones to download this run,
// applying filters and the per-run page_size cap. Episodes that are excluded or skipped have their
// decision reason persisted via setEpisodeDecision for the admin UI and logs; that write is
// best-effort and its error is intentionally discarded, since it only affects a diagnostic label
// and never the exclude/skip decision itself, which is already final by that point in the loop.
//
// viewerPremiumAccess is whether this run's discovery showed the session entitled to Premium
// content; see accessDecision.
func (u *Manager) fetchEpisodes(ctx context.Context, feedConfig *feed.Config, viewerPremiumAccess bool) ([]*model.Episode, error) {
	var (
		feedID         = feedConfig.ID
		downloadList   []*model.Episode
		pageSize       = feedConfig.PageSize
		requiresAccess = providerReportsAccessLevel(feedConfig)
	)

	logger := loggerWithExecution(ctx, log.Fields{"feed_id": feedID, "page_size": pageSize})
	logger.Info("fetching episodes for download")

	// Build the list of files to download
	err := u.db.WalkEpisodes(ctx, feedID, func(episode *model.Episode) error {
		var (
			logger = loggerWithExecution(ctx, log.Fields{"feed_id": feedID, "episode_id": episode.ID})
		)
		if episode.Status != model.EpisodeNew && episode.Status != model.EpisodeError && episode.Status != model.EpisodePlanned {
			if episode.Status != model.EpisodePublished {
				logger.WithField("status", episode.Status).Infof("Video Name: %q already has status %q, so Podsync will not download it again", episode.Title, episode.Status)
				return nil
			}
			if u.audiobookshelfEnabled(feedConfig) {
				current := episode
				if episode.AudiobookshelfLink != nil {
					u.reconcileAudiobookshelfEpisode(ctx, feedConfig, episode)
					var getErr error
					current, getErr = u.db.GetEpisode(ctx, feedID, episode.ID)
					if getErr != nil {
						return errors.Wrapf(getErr, "failed to recheck episode %q after audiobookshelf reconciliation", episode.ID)
					}
					if current.Status == model.EpisodeCleaned {
						return nil
					}
					if current.Status == model.EpisodePublished && current.AudiobookshelfLink == nil {
						return nil
					}
					episode = current
				}
				if episode.AudiobookshelfLink == nil {
					absPath, ok := u.audiobookshelfSource(feedConfig, feed.EpisodeName(feedConfig, episode))
					if ok {
						result, _ := u.abs.Reconcile(absPath, feedConfig.Audiobookshelf.Directory, nil)
						if result.SourceMissing {
							_ = u.markEpisodeCleaned(feedConfig.ID, episode.ID)
							return nil
						}
						if result.Status == audiobookshelf.StatusConflict || result.Status == audiobookshelf.StatusFailed {
							return nil
						}
					}
				}
			}
			mediaPath := fmt.Sprintf("%s/%s", feedID, feed.EpisodeName(feedConfig, episode))
			if _, err := u.fs.Size(ctx, mediaPath); err == nil {
				logger.WithField("media_path", mediaPath).Infof("Video Name: %q already has status %q and media present; reusing it", episode.Title, episode.Status)
				return nil
			} else if !os.IsNotExist(err) {
				return errors.Wrapf(err, "failed to stat episode media %q", mediaPath)
			}
			logger.WithField("media_path", mediaPath).Info("Published episode media is missing; queuing episode for download")
		}

		filter := matchFiltersWithDecision(episode, &feedConfig.Filters)
		if !filter.Matched {
			if err := u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
				return u.recordEpisodeDecision(ctx, feedID, existing, filter.ReasonCode, filter.Reason, filter.Source, filter.Diagnostics)
			}); err != nil {
				return err
			}
			logger.WithFields(itemLogFields(feedConfig, episode, filter.ReasonCode, filter.Reason, filter.Source)).Debug("Excluded item")
			return nil
		}

		if strings.TrimSpace(episode.VideoURL) == "" {
			if err := u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
				return u.recordEpisodeDecision(ctx, feedID, existing, model.ReasonMissingMediaURL, "episode has no downloadable media URL", model.DecisionSourceAutomatic, nil)
			}); err != nil {
				return err
			}
			logger.WithFields(itemLogFields(feedConfig, episode, model.ReasonMissingMediaURL, "episode has no downloadable media URL", model.DecisionSourceAutomatic)).Debug("Skipped item")
			return nil
		}

		if requiresAccess {
			if reasonCode, reason := accessDecision(episode.AccessLevel, viewerPremiumAccess); reasonCode != "" {
				if err := u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
					return u.recordEpisodeDecision(ctx, feedID, existing, reasonCode, reason, model.DecisionSourceAutomatic, map[string]string{"access_level": string(episode.AccessLevel)})
				}); err != nil {
					return err
				}
				logger.WithFields(itemLogFields(feedConfig, episode, reasonCode, reason, model.DecisionSourceAutomatic)).Infof("Video Name: %q was not queued: %s", episode.Title, reason)
				return nil
			}
		}

		// Limit the number of episodes downloaded at once
		pageSize--
		if pageSize < 0 {
			if err := u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
				return u.recordEpisodeDecision(ctx, feedID, existing, model.ReasonPageSizeLimit, "episode was not queued because the per-run page size was reached", model.DecisionSourceConfiguration, nil)
			}); err != nil {
				return err
			}
			logger.WithFields(log.Fields{"title": episode.Title, "page_size": feedConfig.PageSize}).Infof("Video Name: %q was not queued because this sync already reached the configured page_size limit of %d", episode.Title, feedConfig.PageSize)
			return nil
		}

		logger.WithField("title", episode.Title).Infof("Video Name: %q matched the feed rules and was queued for download", episode.Title)
		if err := u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
			existing.Status = model.EpisodePlanned
			return nil
		}); err != nil {
			return err
		}
		downloadList = append(downloadList, episode)
		return nil
	})

	if err != nil {
		return nil, errors.Wrapf(err, "failed to build update list")
	}

	return downloadList, nil
}

// providerReportsAccessLevel reports whether feedConfig's provider publishes per-episode access
// tiers, which makes an unknown tier a reason not to download (see accessDecision).
func providerReportsAccessLevel(feedConfig *feed.Config) bool {
	info, err := builder.ParseURL(feedConfig.URL)
	return err == nil && info.Provider == model.ProviderRumble
}

// accessDecision returns a skip reason for an episode Podsync must not download, or "" to allow
// it. Rumble serves Premium media to any client, so the provider cannot be relied on to refuse an
// unentitled download: Premium episodes are only downloaded when the same run's discovery showed
// the session entitled, and episodes whose tier is unknown are not downloaded at all. Skipped
// episodes stay undownloaded (not failed), and are re-evaluated on every run.
func accessDecision(level model.AccessLevel, viewerPremiumAccess bool) (reasonCode string, reason string) {
	switch level {
	case model.AccessPublic:
		return "", ""
	case model.AccessPremium:
		if viewerPremiumAccess {
			return "", ""
		}
		return model.ReasonEntitlementRequired, "premium episode and the session is not entitled to premium content"
	default:
		return model.ReasonAccessLevelUnknown, "the source did not report this episode's access level"
	}
}

// downloadEpisodes downloads each episode in downloadList and publishes it into storage, or reuses
// an existing file when one is already present. Per-episode status updates (marking an episode
// stored, errored, or reused) are written with UpdateEpisode calls whose errors are intentionally
// discarded: if such a write fails, the episode is simply re-evaluated on the next run, either by
// reconcileFeedState (for episodes left in a transient in-progress state) or by this function's own
// existing-file check (for a reuse write that didn't stick), so failures self-heal rather than
// aborting the whole batch. It writes only the episodes in downloadList; recording a feed-level
// failure is the caller's choice, so episode recovery can download one episode and leave the feed
// record alone.
func (u *Manager) downloadEpisodes(ctx context.Context, feedConfig *feed.Config, downloadList []*model.Episode) (downloadSummary, error) {
	var (
		downloadCount = len(downloadList)
		summary       downloadSummary
		feedID        = feedConfig.ID
	)
	if executionIDFromContext(ctx) == "" {
		ctx, _ = withExecutionID(ctx, feedID)
	}

	if downloadCount > 0 {
		loggerWithExecution(ctx, log.Fields{"feed_id": feedID, "download_count": downloadCount}).Infof("Podsync selected %d episode(s) from feed %q for download", downloadCount, feedID)
	} else {
		loggerWithExecution(ctx, log.Fields{"feed_id": feedID}).Infof("No new episodes from feed %q need to be downloaded", feedID)
		return summary, nil
	}

	// Download pending episodes

	for idx, episode := range downloadList {
		if u.restorePaused() {
			return summary, ErrRestorePaused
		}
		var (
			logger      = loggerWithExecution(ctx, log.Fields{"feed_id": feedID, "index": idx, "episode_id": episode.ID})
			episodeName = feed.EpisodeName(feedConfig, episode)
		)

		// Check whether episode already exists
		size, err := u.fs.Size(ctx, fmt.Sprintf("%s/%s", feedID, episodeName))
		if err == nil {
			logger.WithFields(itemLogFields(feedConfig, episode, model.ReasonAlreadyDownloaded, "matching media file already exists", model.DecisionSourceCache)).WithField("media_path", fmt.Sprintf("%s/%s", feedID, episodeName)).Debug("Reused existing item")

			// File already exists, update file status and disk size
			if err := u.db.UpdateEpisode(feedID, episode.ID, func(episode *model.Episode) error {
				episode.Size = size
				episode.Status = model.EpisodeStored
				episode.LastError = ""
				episode.LastErrorAt = time.Time{}
				episode.FailureCategory = ""
				return u.recordEpisodeDecision(ctx, feedID, episode, model.ReasonAlreadyDownloaded, "matching media file already exists", model.DecisionSourceCache, map[string]string{"media_path": fmt.Sprintf("%s/%s", feedID, episodeName), "size_bytes": fmt.Sprint(size)})
			}); err != nil {
				logger.WithError(err).Error("failed to update file info")
				return summary, err
			}

			summary.ReusedExistingMedia++
			continue
		} else if os.IsNotExist(err) {
			// Will download, do nothing here
		} else {
			logger.WithError(err).Error("failed to stat file")
			return summary, err
		}

		// Download episode to disk
		// We download the episode to a temp directory first to avoid downloading this file by clients
		// while still being processed by youtube-dl (e.g. a file is being downloaded from YT or encoding in progress)

		logger.Infof("Downloading Video Name: %q from %s", episode.Title, redact.Text(episode.VideoURL))
		if err := u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
			existing.Status = model.EpisodeDownloading
			return u.recordEpisodeDecision(ctx, feedID, existing, "downloading", "episode selected for download", model.DecisionSourceAutomatic, nil)
		}); err != nil {
			return summary, err
		}
		downloadEvidence := u.downloadEvidence(feedConfig, episode)
		tempFile, err := u.downloader.Download(ctx, feedConfig, episode)
		if err != nil {
			errText := redact.Text(err.Error())
			// YouTube might block host with HTTP Error 429: Too Many Requests
			// We still need to generate XML, so just stop sending download requests and
			// retry next time
			if errors.Is(err, ytdl.ErrTooManyRequests) {
				u.recordEvidence(ctx, feedID, episode.ID, downloadFailureEvidence(downloadEvidence, err, model.ReasonDownloadFailed, classifyFailure(err)))
				logger.WithFields(itemLogFields(feedConfig, episode, model.ReasonDownloadFailed, "provider rate limit returned too many requests", model.DecisionSourceError)).Warn("Failed item")
				_ = u.db.UpdateEpisode(feedID, episode.ID, func(episode *model.Episode) error {
					episode.Status = model.EpisodeError
					episode.LastError = errText
					episode.LastErrorAt = time.Now().UTC()
					episode.RetryCount++
					episode.FailureCategory = classifyFailure(err)
					return u.recordEpisodeDecision(ctx, feedID, episode, model.ReasonDownloadFailed, "provider rate limit returned too many requests", model.DecisionSourceError, map[string]string{"last_error": errText})
				})
				summary.Failed++
				break
			}

			u.recordEvidence(ctx, feedID, episode.ID, downloadFailureEvidence(downloadEvidence, err, model.ReasonDownloadFailed, classifyFailure(err)))

			// Execute episode download error hooks
			if len(feedConfig.OnEpisodeDownloadError) > 0 {
				env := []string{
					"FEED_NAME=" + feedID,
					"EPISODE_TITLE=" + episode.Title,
					"ERROR_MESSAGE=" + errText,
				}
				u.runHooks(ctx, feedConfig, episode, "on_episode_download_error", feedConfig.OnEpisodeDownloadError, env, logger)
			}

			if err := u.db.UpdateEpisode(feedID, episode.ID, func(episode *model.Episode) error {
				episode.Status = model.EpisodeError
				episode.LastError = errText
				episode.LastErrorAt = time.Now().UTC()
				episode.RetryCount++
				episode.FailureCategory = classifyFailure(err)
				return u.recordEpisodeDecision(ctx, feedID, episode, model.ReasonDownloadFailed, "episode download failed", model.DecisionSourceError, map[string]string{"last_error": errText, "attempts": fmt.Sprint(episode.RetryCount)})
			}); err != nil {
				return summary, err
			}
			logger.WithFields(itemLogFields(feedConfig, episode, model.ReasonDownloadFailed, "episode download failed", model.DecisionSourceError)).WithError(err).Debug("Failed item")
			summary.Failed++

			continue
		}

		u.recordEvidence(ctx, feedID, episode.ID, downloadSuccessEvidence(downloadEvidence))

		logger.Debug("copying file")
		if err := u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
			existing.Status = model.EpisodeProcessing
			return nil
		}); err != nil {
			tempFile.Close()
			return summary, err
		}
		trimmedReader, trimmedCleanup, trimRecord, err := u.trimEpisodeWithRecord(ctx, feedConfig, episode, tempFile)
		if err != nil {
			tempFile.Close()
			logger.WithError(err).Error("signature trim failed")
			if err := u.db.UpdateEpisode(feedID, episode.ID, func(episode *model.Episode) error {
				episode.Status = model.EpisodeError
				episode.LastError = redact.Text(err.Error())
				episode.LastErrorAt = time.Now().UTC()
				episode.RetryCount++
				episode.FailureCategory = model.FailureCategoryProcessing
				return u.recordEpisodeDecision(ctx, feedID, episode, model.ReasonMediaProbeFailed, "signature trim or media processing failed", model.DecisionSourceError, map[string]string{"last_error": redact.Text(err.Error())})
			}); err != nil {
				return summary, err
			}
			summary.Failed++
			continue
		}
		if trimmedCleanup != nil {
			defer trimmedCleanup()
		}
		processedDuration := episode.Duration
		if namedReader, ok := trimmedReader.(interface{ Name() string }); ok {
			if duration := resultDurationOrZero(ctx, namedReader.Name(), logger); duration > 0 {
				processedDuration = int64(duration.Seconds())
			}
		}
		publishResult, err := fs.NewPublisher(u.fs).Publish(ctx, fmt.Sprintf("%s/%s", feedID, episodeName), trimmedReader, fs.PublishOptions{MinSize: 1})
		tempFile.Close()
		if err != nil {
			if trimmedCleanup != nil {
				trimmedCleanup()
			}
			logger.WithError(err).Error("failed to copy file")
			_ = u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
				existing.Status = model.EpisodeError
				existing.LastError = redact.Text(err.Error())
				existing.LastErrorAt = time.Now().UTC()
				existing.RetryCount++
				existing.FailureCategory = model.FailureCategoryStorage
				return u.recordEpisodeDecision(ctx, feedID, existing, model.ReasonStorageWriteFailed, "failed to write media to storage", model.DecisionSourceError, map[string]string{"last_error": redact.Text(err.Error())})
			})
			return summary, err
		}
		if trimmedCleanup != nil {
			trimmedCleanup()
		}

		// Media is final at this point; export failures are logged but never fail the episode.
		u.exportToAudiobookshelf(ctx, feedConfig, episode, episodeName)

		u.runHooks(ctx, feedConfig, episode, "post_episode_download", feedConfig.PostEpisodeDownload, []string{
			"EPISODE_FILE=" + fmt.Sprintf("%s/%s", feedID, episodeName),
			"FEED_NAME=" + feedID,
			"EPISODE_TITLE=" + episode.Title,
		}, logger)

		// Update file status in database

		logger.Infof("Downloaded Video Name: %q to %s", episode.Title, fmt.Sprintf("%s/%s", feedID, episodeName))
		if err := u.db.UpdateEpisode(feedID, episode.ID, func(episode *model.Episode) error {
			episode.Size = publishResult.Size
			if processedDuration > 0 {
				episode.Duration = processedDuration
			}
			episode.Status = model.EpisodeStored
			episode.Trim = trimRecord
			episode.LastError = ""
			episode.LastErrorAt = time.Time{}
			episode.FailureCategory = ""
			return u.recordEpisodeDecision(ctx, feedID, episode, "downloaded", "episode media downloaded successfully", model.DecisionSourceAutomatic, map[string]string{"media_path": fmt.Sprintf("%s/%s", feedID, episodeName), "size_bytes": fmt.Sprint(publishResult.Size)})
		}); err != nil {
			return summary, err
		}
		logger.WithFields(itemLogFields(feedConfig, episode, "downloaded", "episode media downloaded successfully", model.DecisionSourceAutomatic)).WithFields(log.Fields{"output": fmt.Sprintf("%s/%s", feedID, episodeName), "size": publishResult.Size, "duration_seconds": processedDuration}).Debug("Downloaded item")

		summary.Downloaded++
	}

	loggerWithExecution(ctx, log.Fields{"feed_id": feedID, "downloaded": summary.Downloaded, "reused_existing_media": summary.ReusedExistingMedia, "failed": summary.Failed}).Infof("Download stage completed for feed %q: downloaded=%d reused_existing_media=%d failed=%d", feedID, summary.Downloaded, summary.ReusedExistingMedia, summary.Failed)
	return summary, nil
}

// lockFeed serializes work that writes a feed's episodes and XML; it returns the unlock function.
func (u *Manager) lockFeed(feedID string) func() {
	value, _ := u.feedLocks.LoadOrStore(feedID, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (u *Manager) buildXML(ctx context.Context, feedConfig *feed.Config) error {
	return u.publicationService().PublishFeedXML(ctx, feedConfig)
}

func (u *Manager) buildOPML(ctx context.Context) error {
	return u.publicationService().PublishOPML(ctx)
}

func (u *Manager) publicationService() *PublicationService {
	if u.publication == nil {
		u.publication = NewPublicationService(u.db, u.fs, u.currentFeeds(), u.hostname)
		u.publication.lifecycle = u.lifecycle
	}
	return u.publication
}

// BuildOPMLNow rebuilds and publishes OPML immediately, bypassing the OPMLPublisher debounce set by
// SetOPMLPublisher (if any). It is the debounced publisher's own rebuild callback, and is also
// called directly when no OPMLPublisher has been set.
func (u *Manager) BuildOPMLNow(ctx context.Context) error {
	return u.buildOPML(ctx)
}

// FlushOPML forces any pending debounced OPML rebuild (see SetOPMLPublisher) to run now, e.g. during
// graceful shutdown so a rebuild that was still waiting out its debounce window isn't lost. It is a
// no-op if no OPMLPublisher has been set.
func (u *Manager) FlushOPML(ctx context.Context) error {
	if u.opml == nil {
		return nil
	}
	return u.opml.Flush(ctx)
}

func (u *Manager) cleanup(ctx context.Context, feedConfig *feed.Config) error {
	if u.lifecycle != nil {
		states, err := u.lifecycle.FeedLifecycles(ctx)
		if err != nil {
			return errors.Wrap(err, "read feed lifecycle for cleanup")
		}
		for _, state := range states {
			if state.ID == feedConfig.ID && state.Archived() {
				log.WithField("feed_id", feedConfig.ID).Info("skipping automatic retention cleanup because the feed is archived")
				return nil
			}
		}
	}
	list, err := u.cleanupCandidates(ctx, feedConfig)
	if err != nil {
		return err
	}
	return u.removeCleanupCandidates(ctx, feedConfig, list).ErrorOrNil()
}

// removeCleanupCandidates deletes each episode's media and marks it cleaned. A failure for one
// episode is collected and the rest go on.
func (u *Manager) removeCleanupCandidates(ctx context.Context, feedConfig *feed.Config, list []*model.Episode) *multierror.Error {
	var (
		feedID = feedConfig.ID
		logger = log.WithField("feed_id", feedID)
		result *multierror.Error
	)
	for _, episode := range list {
		logger.WithField("episode_id", episode.ID).Infof("deleting %q", episode.Title)

		var (
			episodeName = feed.EpisodeName(feedConfig, episode)
			path        = fmt.Sprintf("%s/%s", feedConfig.ID, episodeName)
		)

		// Remove the Audiobookshelf hardlink first: it can only be verified while the source still exists.
		if err := u.removeFromAudiobookshelf(ctx, feedConfig, episode, episodeName); err != nil {
			result = multierror.Append(result, errors.Wrapf(err, "failed to remove audiobookshelf copy of episode: %s", episode.ID))
			continue
		}

		err := u.fs.Delete(ctx, path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				logger.WithError(err).Errorf("failed to delete episode file: %s", episode.ID)
				result = multierror.Append(result, errors.Wrapf(err, "failed to delete episode: %s", episode.ID))
				continue
			}

			logger.WithField("episode_id", episode.ID).Info("episode was not found - file does not exist")
		}

		if err := u.markEpisodeCleaned(feedID, episode.ID); err != nil {
			result = multierror.Append(result, errors.Wrapf(err, "failed to set state for cleaned episode: %s", episode.ID))
			continue
		}
	}

	return result
}

func (u *Manager) audiobookshelfEnabled(feedConfig *feed.Config) bool {
	return u.abs != nil && feedConfig != nil && feedConfig.Audiobookshelf.Enabled
}

// audiobookshelfSource returns the local path of an episode's Podsync media file.
func (u *Manager) audiobookshelfSource(feedConfig *feed.Config, episodeName string) (string, bool) {
	localFS, ok := u.fs.(*fs.Local)
	if !ok {
		return "", false
	}
	return filepath.Join(localFS.RootDir(), feedConfig.ID, episodeName), true
}

func audiobookshelfLogger(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, result audiobookshelf.Result) log.FieldLogger {
	fields := log.Fields{
		"feed_id":          feedConfig.ID,
		"episode_id":       episode.ID,
		"title":            episode.Title,
		"source_path":      result.Source,
		"destination_path": result.Destination,
		"status":           result.Status,
	}
	if result.Inode != 0 {
		fields["inode"] = result.Inode
		fields["links"] = result.Links
	}
	if result.Status == audiobookshelf.StatusCrossDevice {
		fields["source_device"] = result.SourceDevice
		fields["destination_device"] = result.DestinationDevice
	}
	return loggerWithExecution(ctx, fields)
}

// saveAudiobookshelfLink persists the verified hardlink so it can later be recognized as Podsync's own.
func (u *Manager) saveAudiobookshelfLink(feedID string, episode *model.Episode, record *model.HardlinkRecord) error {
	if record == nil || (episode.AudiobookshelfLink != nil && *episode.AudiobookshelfLink == *record) {
		return nil
	}
	return u.db.UpdateEpisode(feedID, episode.ID, func(existing *model.Episode) error {
		existing.AudiobookshelfLink = record
		return nil
	})
}

// markEpisodeCleaned records that an episode's media is gone, matching what cleanup does. It keeps
// the episode's discovery metadata, stable ID and GUID so the record can still be restored later.
func (u *Manager) markEpisodeCleaned(feedID, episodeID string) error {
	return u.db.UpdateEpisode(feedID, episodeID, func(episode *model.Episode) error {
		episode.Status = model.EpisodeCleaned
		episode.AudiobookshelfLink = nil
		return nil
	})
}

// reconcileAudiobookshelf keeps Audiobookshelf and Podsync mirrored for every retained episode:
// it backfills and repairs missing links, and propagates deletions made on either side. This pass
// also retries earlier export failures.
func (u *Manager) reconcileAudiobookshelf(ctx context.Context, feedConfig *feed.Config) {
	if !u.audiobookshelfEnabled(feedConfig) {
		return
	}
	var episodes []*model.Episode
	if err := u.db.WalkEpisodes(ctx, feedConfig.ID, func(episode *model.Episode) error {
		if model.IsEpisodePublishable(episode.Status) {
			episodes = append(episodes, episode)
		}
		return nil
	}); err != nil {
		loggerWithExecution(ctx, log.Fields{"feed_id": feedConfig.ID}).WithError(err).Warn("failed to list episodes for audiobookshelf reconciliation")
		return
	}
	for _, episode := range episodes {
		u.reconcileAudiobookshelfEpisode(ctx, feedConfig, episode)
	}
}

func (u *Manager) reconcileAudiobookshelfEpisode(ctx context.Context, feedConfig *feed.Config, episode *model.Episode) {
	episodeName := feed.EpisodeName(feedConfig, episode)
	source, ok := u.audiobookshelfSource(feedConfig, episodeName)
	if !ok {
		return
	}
	result, err := u.abs.Reconcile(source, feedConfig.Audiobookshelf.Directory, episode.AudiobookshelfLink)
	logger := audiobookshelfLogger(ctx, feedConfig, episode, result)

	// An unverifiable library file after the Podsync file is gone is expected; the episode is still cleaned below.
	unverifiedOrphan := result.SourceMissing && errors.Is(err, audiobookshelf.ErrUnverified)
	if err != nil && !unverifiedOrphan {
		metricABSExportFailures.Add(1)
		logger.WithError(err).Warn("audiobookshelf reconciliation failed; Podsync episode is unaffected and it will be retried next run")
		return
	}

	switch {
	case result.Status == audiobookshelf.StatusLinked || result.Status == audiobookshelf.StatusAlreadyLinked:
		if result.Status == audiobookshelf.StatusLinked {
			metricABSLinksCreated.Add(1)
			logger.Infof("Linked Video Name: %q into Audiobookshelf", episode.Title)
		} else {
			logger.Debug("audiobookshelf hardlink already present")
		}
		if err := u.saveAudiobookshelfLink(feedConfig.ID, episode, result.Record); err != nil {
			logger.WithError(err).Warn("failed to record audiobookshelf hardlink")
		}

	case result.Status == audiobookshelf.StatusDeletedInLibrary:
		// Deleted in Audiobookshelf: remove the Podsync copy too.
		if err := u.fs.Delete(ctx, fmt.Sprintf("%s/%s", feedConfig.ID, episodeName)); err != nil && !errors.Is(err, os.ErrNotExist) {
			logger.WithError(err).Error("failed to remove Podsync copy of episode deleted in Audiobookshelf")
			return
		}
		if err := u.markEpisodeCleaned(feedConfig.ID, episode.ID); err != nil {
			logger.WithError(err).Error("failed to mark episode deleted in Audiobookshelf as cleaned")
			return
		}
		metricABSMirroredDeletions.Add(1)
		logger.Infof("Video Name: %q was deleted in Audiobookshelf; removed it from Podsync", episode.Title)

	case result.SourceMissing:
		// Deleted from Podsync storage outside cleanup: the Audiobookshelf link was removed if it was verifiably ours.
		if result.Status == audiobookshelf.StatusRemoved {
			metricABSLinksRemoved.Add(1)
		}
		if err != nil {
			logger.WithError(err).Warn("Podsync media is gone; audiobookshelf file could not be verified as Podsync's hardlink and was left in place")
		}
		if err := u.markEpisodeCleaned(feedConfig.ID, episode.ID); err != nil {
			logger.WithError(err).Error("failed to mark episode with missing media as cleaned")
			return
		}
		metricABSMirroredDeletions.Add(1)
		logger.Infof("Video Name: %q was deleted from Podsync storage; mirrored the deletion to Audiobookshelf", episode.Title)
	}
}

// exportToAudiobookshelf hardlinks a newly published episode into the feed's Audiobookshelf directory.
// Audiobookshelf is a secondary target: failures are logged and counted, never persisted as episode state.
func (u *Manager) exportToAudiobookshelf(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, episodeName string) {
	if !u.audiobookshelfEnabled(feedConfig) {
		return
	}
	source, ok := u.audiobookshelfSource(feedConfig, episodeName)
	if !ok {
		metricABSExportFailures.Add(1)
		loggerWithExecution(ctx, log.Fields{"feed_id": feedConfig.ID, "episode_id": episode.ID}).Warn("audiobookshelf export requires local storage; skipping")
		return
	}
	result, err := u.abs.Export(source, feedConfig.Audiobookshelf.Directory)
	logger := audiobookshelfLogger(ctx, feedConfig, episode, result)
	if err != nil {
		metricABSExportFailures.Add(1)
		logger.WithError(err).Warn("audiobookshelf hardlink export failed; Podsync episode is unaffected and export will be retried next run")
		return
	}
	if result.Status == audiobookshelf.StatusLinked {
		metricABSLinksCreated.Add(1)
		logger.Infof("Linked Video Name: %q into Audiobookshelf", episode.Title)
	} else {
		logger.Debug("audiobookshelf hardlink already present")
	}
	if err := u.saveAudiobookshelfLink(feedConfig.ID, episode, result.Record); err != nil {
		logger.WithError(err).Warn("failed to record audiobookshelf hardlink")
	}
}

// removeFromAudiobookshelf deletes the episode's Audiobookshelf hardlink so the library mirrors Podsync.
// It returns an error only when the Podsync copy should be kept so cleanup can retry next run
// (for example, the library is not mounted or the file cannot be deleted); unrelated files at the
// destination are logged and left in place.
func (u *Manager) removeFromAudiobookshelf(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, episodeName string) error {
	if !u.audiobookshelfEnabled(feedConfig) {
		return nil
	}
	source, ok := u.audiobookshelfSource(feedConfig, episodeName)
	if !ok {
		return nil
	}
	result, err := u.abs.Remove(source, feedConfig.Audiobookshelf.Directory, episode.AudiobookshelfLink)
	logger := audiobookshelfLogger(ctx, feedConfig, episode, result)
	switch {
	case err == nil && result.Status == audiobookshelf.StatusRemoved:
		metricABSLinksRemoved.Add(1)
		logger.Infof("Removed Video Name: %q from Audiobookshelf", episode.Title)
		return nil
	case err == nil:
		logger.Debug("no audiobookshelf copy to remove")
		return nil
	case errors.Is(err, audiobookshelf.ErrConflict), errors.Is(err, audiobookshelf.ErrUnverified):
		logger.WithError(err).Warn("audiobookshelf file is not Podsync's hardlink; left in place during cleanup")
		return nil
	default:
		logger.WithError(err).Error("failed to remove audiobookshelf copy; keeping Podsync copy so cleanup retries next run")
		return err
	}
}

func (u *Manager) reconcileFeedState(ctx context.Context, feedConfig *feed.Config) error {
	logger := loggerWithExecution(ctx, log.Fields{"feed_id": feedConfig.ID})
	updated := 0
	err := u.db.WalkEpisodes(ctx, feedConfig.ID, func(episode *model.Episode) error {
		switch episode.Status {
		case model.EpisodePlanned, model.EpisodeDownloading, model.EpisodeProcessing, model.EpisodeStored:
			updated++
			return u.db.UpdateEpisode(feedConfig.ID, episode.ID, func(existing *model.Episode) error {
				existing.Status = model.EpisodeError
				existing.LastError = "recovered from interrupted update"
				existing.LastErrorAt = time.Now().UTC()
				existing.RetryCount++
				existing.FailureCategory = model.FailureCategoryUnknown
				return u.recordEpisodeDecision(ctx, feedConfig.ID, existing, model.ReasonRecoveredInterruptedRun, "recovered from interrupted update", model.DecisionSourceError, nil)
			})
		default:
			return nil
		}
	})
	if err != nil {
		return err
	}
	if updated > 0 {
		metricReconciledEpisodes.Add(int64(updated))
		logger.WithField("reconciled_episodes", updated).Warn("reconciled incomplete episode states before update")
	}
	return nil
}

// countPublishableEpisodes returns how many of the feed's known episodes are currently publishable,
// for the sync summary log line. A WalkEpisodes failure only degrades that diagnostic count (to
// whatever was tallied before the error) and is intentionally not propagated.
func (u *Manager) countPublishableEpisodes(ctx context.Context, feedID string) int {
	count := 0
	_ = u.db.WalkEpisodes(ctx, feedID, func(episode *model.Episode) error {
		if model.IsEpisodePublishable(episode.Status) {
			count++
		}
		return nil
	})
	return count
}

func setEpisodeDecision(episode *model.Episode, reasonCode, reason, source string, diagnostics map[string]string) {
	episode.ReasonCode = reasonCode
	episode.Reason = reason
	episode.DecisionSource = source
	episode.ProcessedAt = time.Now().UTC()
	episode.Diagnostics = diagnostics
}

func itemLogFields(feedConfig *feed.Config, episode *model.Episode, reasonCode, reason, source string) log.Fields {
	fields := log.Fields{"feed_id": feedConfig.ID, "source_url": redact.Text(feedConfig.URL), "reason": reasonCode, "reason_message": redact.Text(reason), "decision_source": source}
	if episode != nil {
		fields["guid"] = episode.ID
		fields["title"] = episode.Title
		fields["published_at"] = episode.PubDate
		if episode.VideoURL != "" {
			fields["media_url"] = redact.Text(episode.VideoURL)
		}
	}
	return fields
}

func logFeedSyncSummary(logger log.FieldLogger, summary *FeedSyncSummary) {
	logger.WithFields(log.Fields{
		"feed_id":               summary.FeedID,
		"feed_title":            summary.FeedTitle,
		"source_items_found":    summary.SourceItemsFound,
		"new_items_discovered":  summary.NewItemsDiscovered,
		"already_known":         summary.AlreadyKnown,
		"downloaded":            summary.Downloaded,
		"reused_existing_media": summary.ReusedExistingMedia,
		"skipped":               summary.Skipped,
		"excluded":              summary.Excluded,
		"failed":                summary.Failed,
		"generated_feed_items":  summary.GeneratedFeedItems,
		"duration":              summary.Duration,
	}).Info("Sync completed for feed")
}

func classifyFailure(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ytdl.ErrTooManyRequests) {
		return model.FailureCategoryProvider
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "timeout"), strings.Contains(message, "connection"), strings.Contains(message, "network"):
		return model.FailureCategoryNetwork
	case strings.Contains(message, "ffmpeg"), strings.Contains(message, "ffprobe"), strings.Contains(message, "signature"):
		return model.FailureCategoryProcessing
	default:
		return model.FailureCategoryUnknown
	}
}
