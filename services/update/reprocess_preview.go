package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// ErrReprocessPreviewStale means the feed settings or selected episodes changed after preview.
var ErrReprocessPreviewStale = errors.New("the reprocess preview changed; review it again")

// ReprocessEpisode names one downloaded episode whose stored media would be replaced.
type ReprocessEpisode struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	CurrentSize int64  `json:"current_size"`
}

// ReprocessPreview is the complete plan for a feed or one episode, before any media is written.
type ReprocessPreview struct {
	FeedID   string             `json:"feed_id"`
	Episodes []ReprocessEpisode `json:"episodes"`
	Token    string             `json:"token"`
	Scope    string             `json:"scope"`
	Warning  string             `json:"warning"`
}

// PreviewReprocess lists every stored episode selected for replacement. The actual cuts can only
// be known after downloading current source media, so the preview says so explicitly.
func (u *Manager) PreviewReprocess(ctx context.Context, feedID, episodeID string) (ReprocessPreview, error) {
	config := u.currentFeeds()[feedID]
	if config == nil {
		return ReprocessPreview{}, errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	preview := ReprocessPreview{FeedID: feedID, Episodes: []ReprocessEpisode{}, Scope: "feed", Warning: "The source media may have changed since the stored copy. Exact cuts are known only after re-downloading."}
	if episodeID != "" {
		preview.Scope = "episode"
		episode, err := u.db.GetEpisode(ctx, feedID, episodeID)
		if err != nil {
			return ReprocessPreview{}, err
		}
		if !model.IsEpisodePublishable(episode.Status) {
			return ReprocessPreview{}, &AudioRequestError{Message: "only downloaded episodes can be reprocessed"}
		}
		preview.Episodes = append(preview.Episodes, ReprocessEpisode{ID: episode.ID, Title: episode.Title, CurrentSize: episode.Size})
	} else {
		if err := u.db.WalkEpisodes(ctx, feedID, func(episode *model.Episode) error {
			if model.IsEpisodePublishable(episode.Status) {
				preview.Episodes = append(preview.Episodes, ReprocessEpisode{ID: episode.ID, Title: episode.Title, CurrentSize: episode.Size})
			}
			return nil
		}); err != nil {
			return ReprocessPreview{}, err
		}
	}
	sort.Slice(preview.Episodes, func(i, j int) bool { return preview.Episodes[i].ID < preview.Episodes[j].ID })
	token, err := reprocessToken(config, preview)
	if err != nil {
		return ReprocessPreview{}, err
	}
	preview.Token = token
	return preview, nil
}

func reprocessToken(config *feed.Config, preview ReprocessPreview) (string, error) {
	data, err := json.Marshal(struct {
		Config   *feed.Config
		Scope    string
		Episodes []ReprocessEpisode
	}{config, preview.Scope, preview.Episodes})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
