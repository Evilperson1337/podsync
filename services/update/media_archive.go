package update

import (
	"context"
	"fmt"
	"os"
	"sort"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/model"
)

// ArchiveInventory streams checksum reads from local storage or authenticated S3 objects.
func (u *Manager) ArchiveInventory(ctx context.Context, progress func(int, int)) ([]archive.Object, error) {
	storage, ok := u.fs.(fs.ArchiveStorage)
	if !ok {
		return nil, &AudioRequestError{Message: "this storage backend does not support archive inventory"}
	}
	return archive.Inventory(ctx, storage, progress)
}

// ArchiveReport reads the checksum inventory and classifies its objects against current episode
// and feed references. Findings stay separate from persisted episode lifecycle states.
func (u *Manager) ArchiveReport(ctx context.Context, progress func(int, int)) (archive.Report, error) {
	objects, err := u.ArchiveInventory(ctx, progress)
	if err != nil {
		return archive.Report{}, err
	}
	index, err := u.archiveIndex(ctx)
	if err != nil {
		return archive.Report{}, err
	}
	list := make([]fs.Object, 0, len(objects))
	for _, object := range objects {
		list = append(list, object.Object)
	}
	findings := index.Classify(list, "")
	return archive.Report{Objects: objects, Findings: findings, FindingCounts: archive.CountFindings(findings)}, nil
}

func (u *Manager) selectCleanupCandidates(ctx context.Context, config *feed.Config) ([]*model.Episode, error) {
	if config.Clean == nil || config.Clean.KeepLast < 1 {
		return nil, nil
	}
	policies, err := u.retainedEpisodePolicies(ctx, config.ID)
	if err != nil {
		return nil, err
	}
	var episodes []*model.Episode
	if err := u.db.WalkEpisodes(ctx, config.ID, func(episode *model.Episode) error {
		if model.IsEpisodePublishable(episode.Status) {
			episodes = append(episodes, episode)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Slice(episodes, func(i, j int) bool {
		if episodes[i].PubDate.Equal(episodes[j].PubDate) {
			return episodes[i].ID < episodes[j].ID
		}
		return episodes[i].PubDate.After(episodes[j].PubDate)
	})
	if len(episodes) <= config.Clean.KeepLast {
		return nil, nil
	}
	var candidates []*model.Episode
	for _, episode := range episodes[config.Clean.KeepLast:] {
		if policy := policies[episode.ID]; !policy.Protected && !policy.Unpublished {
			candidates = append(candidates, episode)
		}
	}
	return candidates, nil
}

func (u *Manager) cleanupCandidates(ctx context.Context, config *feed.Config) ([]*model.Episode, error) {
	candidates, err := u.selectCleanupCandidates(ctx, config)
	if err != nil || len(candidates) == 0 {
		return candidates, err
	}
	index, err := u.archiveIndex(ctx)
	if err != nil {
		return nil, err
	}
	return dropSharedCandidates(config, candidates, index), nil
}

type CleanupObject struct {
	EpisodeID string `json:"episode_id"`
	Title     string `json:"title"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256,omitempty"`
	Missing   bool   `json:"missing"`
}

type CleanupPreview struct {
	FeedID        string            `json:"feed_id"`
	Candidates    []CleanupObject   `json:"candidates"`
	Bytes         int64             `json:"bytes"`
	Warning       string            `json:"warning"`
	Findings      []archive.Finding `json:"findings"`
	FindingCounts map[string]int    `json:"finding_counts"`
}

// cleanupWarning is what every cleanup plan says beside its candidates.
const cleanupWarning = "Dry run: nothing is deleted until the feed ID is typed to confirm. Protected and unpublished episodes are retained. Shared, unknown and staged objects are reported as findings and never deleted by cleanup. Scheduled retention continues under its configured policy."

// ArchiveCleanupPreview is the dry-run plan of a storage cleanup. It uses the same candidate
// selector as scheduled retention and changes no files or records.
func (u *Manager) ArchiveCleanupPreview(ctx context.Context, feedID string) (CleanupPreview, error) {
	unlock := u.lockFeed(feedID)
	defer unlock()
	plan, _, _, err := u.planCleanupLocked(ctx, feedID)
	return plan, err
}

// CleanupResult is what a storage cleanup deleted.
type CleanupResult struct {
	Deleted int   `json:"deleted"`
	Bytes   int64 `json:"bytes"`
}

// ArchiveCleanup deletes the media of exactly the candidates in the plan it computes, and only if
// accept approves that plan. The plan is computed and carried out under the feed's lock, so an
// update cannot change the candidates in between; the caller's token check covers any change
// before it. The feed's RSS is rebuilt afterwards; an empty plan changes nothing.
func (u *Manager) ArchiveCleanup(ctx context.Context, feedID string, accept func(CleanupPreview) error) (CleanupResult, error) {
	unlock := u.lockFeed(feedID)
	defer unlock()
	plan, config, candidates, err := u.planCleanupLocked(ctx, feedID)
	if err != nil {
		return CleanupResult{}, err
	}
	if err := accept(plan); err != nil {
		return CleanupResult{}, err
	}
	if len(candidates) == 0 {
		return CleanupResult{}, nil
	}
	removed := u.removeCleanupCandidates(ctx, config, candidates)
	if err := u.buildXML(ctx, config); err != nil {
		removed = multierror.Append(removed, errors.Wrap(err, "rebuild feed after cleanup"))
	}
	result := CleanupResult{Deleted: len(candidates), Bytes: plan.Bytes}
	return result, removed.ErrorOrNil()
}

func (u *Manager) planCleanupLocked(ctx context.Context, feedID string) (CleanupPreview, *feed.Config, []*model.Episode, error) {
	config := u.currentFeeds()[feedID]
	if config == nil {
		return CleanupPreview{}, nil, nil, model.ErrNotFound
	}
	storage, ok := u.fs.(fs.ArchiveStorage)
	if !ok {
		return CleanupPreview{}, nil, nil, &AudioRequestError{Message: "this storage backend does not support archive previews"}
	}
	index, err := u.archiveIndex(ctx)
	if err != nil {
		return CleanupPreview{}, nil, nil, err
	}
	objects, err := storage.ListObjects(ctx)
	if err != nil {
		return CleanupPreview{}, nil, nil, err
	}
	findings := index.Classify(objects, feedID)
	allCandidates, err := u.selectCleanupCandidates(ctx, config)
	if err != nil {
		return CleanupPreview{}, nil, nil, err
	}
	candidates := dropSharedCandidates(config, allCandidates, index)
	plan := CleanupPreview{
		FeedID: feedID, Candidates: []CleanupObject{}, Warning: cleanupWarning,
		Findings: findings, FindingCounts: archive.CountFindings(findings),
	}
	for _, episode := range candidates {
		item := CleanupObject{EpisodeID: episode.ID, Title: episode.Title, Name: fmt.Sprintf("%s/%s", feedID, feed.EpisodeName(config, episode))}
		item.SHA256, item.Size, err = archive.Checksum(ctx, storage, item.Name)
		if os.IsNotExist(err) {
			item.Missing = true
		} else if err != nil {
			return CleanupPreview{}, nil, nil, err
		}
		plan.Candidates = append(plan.Candidates, item)
		plan.Bytes += item.Size
	}
	return plan, config, candidates, nil
}
