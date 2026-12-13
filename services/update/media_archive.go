package update

import (
	"context"
	"fmt"
	"os"
	"sort"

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

func (u *Manager) cleanupCandidates(ctx context.Context, config *feed.Config) ([]*model.Episode, error) {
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

type CleanupObject struct {
	EpisodeID string `json:"episode_id"`
	Title     string `json:"title"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256,omitempty"`
	Missing   bool   `json:"missing"`
}

type CleanupPreview struct {
	FeedID     string          `json:"feed_id"`
	Candidates []CleanupObject `json:"candidates"`
	Bytes      int64           `json:"bytes"`
	Warning    string          `json:"warning"`
}

// ArchiveCleanupPreview uses the same candidate selector as scheduled retention, but changes no
// files or records. Manual execution remains unavailable until typed confirmation in P6-7.
func (u *Manager) ArchiveCleanupPreview(ctx context.Context, feedID string) (CleanupPreview, error) {
	unlock := u.lockFeed(feedID)
	defer unlock()
	config := u.currentFeeds()[feedID]
	if config == nil {
		return CleanupPreview{}, model.ErrNotFound
	}
	storage, ok := u.fs.(fs.ArchiveStorage)
	if !ok {
		return CleanupPreview{}, &AudioRequestError{Message: "this storage backend does not support archive previews"}
	}
	candidates, err := u.cleanupCandidates(ctx, config)
	if err != nil {
		return CleanupPreview{}, err
	}
	plan := CleanupPreview{FeedID: feedID, Candidates: []CleanupObject{}, Warning: "Preview only; no files are deleted here. Protected and unpublished episodes are retained. Scheduled retention continues under its configured policy."}
	for _, episode := range candidates {
		item := CleanupObject{EpisodeID: episode.ID, Title: episode.Title, Name: fmt.Sprintf("%s/%s", feedID, feed.EpisodeName(config, episode))}
		item.SHA256, item.Size, err = archive.Checksum(ctx, storage, item.Name)
		if os.IsNotExist(err) {
			item.Missing = true
		} else if err != nil {
			return CleanupPreview{}, err
		}
		plan.Candidates = append(plan.Candidates, item)
		plan.Bytes += item.Size
	}
	return plan, nil
}
