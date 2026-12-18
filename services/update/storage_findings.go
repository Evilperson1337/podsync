package update

import (
	"context"
	"fmt"
	"sort"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// archiveIndex builds the reference index shared by archive findings, cleanup and deletion
// checks. It reads current feed configuration, episode records and ledger policies, and changes
// nothing.
func (u *Manager) archiveIndex(ctx context.Context) (*archive.Index, error) {
	feeds := u.currentFeeds()
	feedIDs := make([]string, 0, len(feeds))
	for id, config := range feeds {
		if config != nil {
			feedIDs = append(feedIDs, id)
		}
	}
	sort.Strings(feedIDs)
	references := []archive.Reference{{Name: "podsync.opml", Kind: archive.ReferenceOPML}}
	for _, id := range feedIDs {
		config := feeds[id]
		references = append(references, archive.Reference{Name: id + ".xml", Kind: archive.ReferencePublication, FeedID: id})
		policies, err := u.retainedEpisodePolicies(ctx, id)
		if err != nil {
			return nil, err
		}
		if err := u.db.WalkEpisodes(ctx, id, func(episode *model.Episode) error {
			if episode == nil || episode.ID == "" {
				return nil
			}
			policy := policies[episode.ID]
			references = append(references, archive.Reference{
				Name:        fmt.Sprintf("%s/%s", id, feed.EpisodeName(config, episode)),
				Kind:        archive.ReferenceMedia,
				FeedID:      id,
				EpisodeID:   episode.ID,
				Title:       episode.Title,
				Protected:   policy.Protected,
				Unpublished: policy.Unpublished,
				Expected:    model.IsEpisodePublishable(episode.Status),
			})
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return archive.NewIndex(references, feedIDs), nil
}

// dropSharedCandidates removes episodes whose media object is shared or staged, so no cleanup
// path can delete an object with ambiguous ownership.
func dropSharedCandidates(config *feed.Config, candidates []*model.Episode, index *archive.Index) []*model.Episode {
	if len(candidates) == 0 {
		return candidates
	}
	kept := make([]*model.Episode, 0, len(candidates))
	for _, episode := range candidates {
		name := fmt.Sprintf("%s/%s", config.ID, feed.EpisodeName(config, episode))
		if archive.IsStaged(name) || index.Shared(name) {
			continue
		}
		kept = append(kept, episode)
	}
	return kept
}
