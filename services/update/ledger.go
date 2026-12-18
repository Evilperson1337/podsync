package update

import (
	"context"
	"sort"
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
)

// EpisodePolicies is the management store's independent ledger policy and audit layer.
type EpisodePolicies interface {
	EpisodePolicies(context.Context, string) (map[string]mgmtstore.EpisodePolicy, error)
	ChangeEpisodePolicy(context.Context, string, string, string, string, int64) (mgmtstore.EpisodePolicy, error)
}

// SetEpisodePolicies enables cleanup protection and manual publication choices.
func (u *Manager) SetEpisodePolicies(store EpisodePolicies) {
	u.policies = store
	u.publicationService().policies = store
}

// LedgerEpisode is one stored episode with its lifecycle and administrator choices.
type LedgerEpisode struct {
	ID         string              `json:"id"`
	Title      string              `json:"title"`
	Status     model.EpisodeStatus `json:"status"`
	PubDate    time.Time           `json:"pub_date"`
	ReasonCode string              `json:"reason_code,omitempty"`
	Reason     string              `json:"reason,omitempty"`
	Downloaded bool                `json:"downloaded"`
	mgmtstore.EpisodePolicy
}

// EpisodeLedger lists every known episode, including failures and cleanup records.
func (u *Manager) EpisodeLedger(ctx context.Context, feedID string) ([]LedgerEpisode, error) {
	if u.currentFeeds()[feedID] == nil {
		return nil, model.ErrNotFound
	}
	policies, err := u.policies.EpisodePolicies(ctx, feedID)
	if err != nil {
		return nil, err
	}
	items := []LedgerEpisode{}
	err = u.publicationService().readStorage().WalkEpisodes(ctx, feedID, func(episode *model.Episode) error {
		items = append(items, LedgerEpisode{ID: episode.ID, Title: episode.Title, Status: episode.Status, PubDate: episode.PubDate, ReasonCode: episode.ReasonCode, Reason: episode.Reason, Downloaded: model.IsEpisodePublishable(episode.Status), EpisodePolicy: policies[episode.ID]})
		return nil
	})
	sort.Slice(items, func(i, j int) bool {
		if items[i].PubDate.Equal(items[j].PubDate) {
			return items[i].ID < items[j].ID
		}
		return items[i].PubDate.After(items[j].PubDate)
	})
	return items, err
}

// LedgerChange reports both the durable choice and whether publication was refreshed.
type LedgerChange struct {
	mgmtstore.EpisodePolicy
	Published bool   `json:"published"`
	Warning   string `json:"warning,omitempty"`
}

// ChangeLedgerEpisode serializes an administrator action with sync, cleanup and reprocessing.
func (u *Manager) ChangeLedgerEpisode(ctx context.Context, feedID, episodeID, action, actor string, revision int64) (LedgerChange, error) {
	unlock := u.lockFeed(feedID)
	defer unlock()
	config := u.currentFeeds()[feedID]
	if config == nil {
		return LedgerChange{}, model.ErrNotFound
	}
	episode, err := u.db.GetEpisode(ctx, feedID, episodeID)
	if err != nil {
		return LedgerChange{}, err
	}
	if action == "unpublish" || action == "undo_unpublish" {
		if !model.IsEpisodePublishable(episode.Status) {
			return LedgerChange{}, &AudioRequestError{Message: "only downloaded episodes can be unpublished or returned to the feed"}
		}
		if action == "undo_unpublish" {
			if _, err := u.fs.Size(ctx, feedID+"/"+feed.EpisodeName(config, episode)); err != nil {
				return LedgerChange{}, &AudioRequestError{Message: "the stored media is unavailable; restore it before undoing unpublish"}
			}
		}
	}
	policy, err := u.policies.ChangeEpisodePolicy(ctx, feedID, episodeID, action, actor, revision)
	if err != nil {
		return LedgerChange{EpisodePolicy: policy}, err
	}
	result := LedgerChange{EpisodePolicy: policy, Published: true}
	if action == "unpublish" || action == "undo_unpublish" {
		if err := u.publicationService().PublishEpisodeXML(ctx, config, episodeID); err != nil {
			result.Published = false
			result.Warning = "The choice was saved, but the RSS feed could not be rebuilt. Retry the action to publish it."
		}
	}
	return result, nil
}

func (u *Manager) retainedEpisodePolicies(ctx context.Context, feedID string) (map[string]mgmtstore.EpisodePolicy, error) {
	if u.policies == nil {
		return nil, nil
	}
	policies, err := u.policies.EpisodePolicies(ctx, feedID)
	return policies, errors.Wrap(err, "read episode cleanup protection")
}
