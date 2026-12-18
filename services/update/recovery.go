package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/redact"
)

// ErrRecoveryPreviewStale means the episode or its feed's settings changed after the recovery preview.
var ErrRecoveryPreviewStale = errors.New("the recovery preview changed; review it again")

// EpisodeState is the part of an episode record that a recovery changes.
type EpisodeState struct {
	Status          string `json:"status"`
	ReasonCode      string `json:"reason_code,omitempty"`
	Reason          string `json:"reason,omitempty"`
	LastError       string `json:"last_error,omitempty"`
	FailureCategory string `json:"failure_category,omitempty"`
	RetryCount      int    `json:"retry_count"`
}

// Recovery artifact kinds and changes.
const (
	RecoveryArtifactMedia          = "media"
	RecoveryArtifactFeedXML        = "feed_xml"
	RecoveryArtifactAudiobookshelf = "audiobookshelf"

	RecoveryWrite   = "write"
	RecoveryReuse   = "reuse"
	RecoveryRebuild = "rebuild"
	RecoveryLink    = "link"
)

// RecoveryArtifact is one file a recovery writes or reuses.
type RecoveryArtifact struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Change string `json:"change"`
}

// RecoveryPreview is everything a recovery of one failed episode would change, before it changes
// anything. Recovery runs the feed run's download step for this one episode: Current is the
// episode as stored, Recovered is the episode after a successful download.
type RecoveryPreview struct {
	FeedID    string             `json:"feed_id"`
	EpisodeID string             `json:"episode_id"`
	Title     string             `json:"title"`
	Current   EpisodeState       `json:"current"`
	Recovered EpisodeState       `json:"recovered"`
	Artifacts []RecoveryArtifact `json:"artifacts"`
	Warning   string             `json:"warning"`
	Token     string             `json:"token"`
}

// PreviewRecovery describes the recovery of one episode whose download failed or whose media was
// removed by cleanup. Any other episode is refused with an *AudioRequestError that says what to do
// instead.
func (u *Manager) PreviewRecovery(ctx context.Context, feedID, episodeID string) (RecoveryPreview, error) {
	config := u.currentFeeds()[feedID]
	if config == nil {
		return RecoveryPreview{}, errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	episode, err := u.db.GetEpisode(ctx, feedID, episodeID)
	if err != nil {
		return RecoveryPreview{}, err
	}
	if err := recoverable(config, episode); err != nil {
		return RecoveryPreview{}, err
	}

	episodeName := feed.EpisodeName(config, episode)
	mediaPath := fmt.Sprintf("%s/%s", feedID, episodeName)
	media := RecoveryArtifact{Kind: RecoveryArtifactMedia, Path: mediaPath, Change: RecoveryWrite}
	recovered := EpisodeState{Status: string(model.EpisodePublished), ReasonCode: "downloaded", Reason: "episode media downloaded successfully", RetryCount: episode.RetryCount}
	if _, err := u.fs.Size(ctx, mediaPath); err == nil {
		media.Change = RecoveryReuse
		recovered.ReasonCode, recovered.Reason = model.ReasonAlreadyDownloaded, "matching media file already exists"
	} else if !os.IsNotExist(err) {
		return RecoveryPreview{}, errors.Wrap(err, "check recovery media")
	}
	warning := "Recovery downloads this episode again from its source with the feed's current settings. If the download fails, the episode stays failed and the attempt is added to its history. No other episode changes."
	if episode.Status == model.EpisodeCleaned {
		warning = "Recovery downloads this cleaned episode again from its source with the feed's current settings. Its original metadata and history are kept. If the download fails, the episode stays cleaned and the attempt is added to its history. No other episode changes."
	}
	preview := RecoveryPreview{
		FeedID:    feedID,
		EpisodeID: episode.ID,
		Title:     episode.Title,
		Current: EpisodeState{
			Status:          string(episode.Status),
			ReasonCode:      episode.ReasonCode,
			Reason:          episode.Reason,
			LastError:       episode.LastError,
			FailureCategory: episode.FailureCategory,
			RetryCount:      episode.RetryCount,
		},
		Recovered: recovered,
		Artifacts: []RecoveryArtifact{media, {Kind: RecoveryArtifactFeedXML, Path: feedID + ".xml", Change: RecoveryRebuild}},
		Warning:   warning,
	}
	if u.audiobookshelfEnabled(config) {
		preview.Artifacts = append(preview.Artifacts, RecoveryArtifact{Kind: RecoveryArtifactAudiobookshelf, Path: config.Audiobookshelf.Directory, Change: RecoveryLink})
	}
	if len(config.PostEpisodeDownload) > 0 {
		preview.Warning += " The feed's post-download hooks run after the media is written."
	}
	if preview.Token, err = recoveryToken(config, episode, preview); err != nil {
		return RecoveryPreview{}, err
	}
	return preview, nil
}

// recoverable refuses every episode except one whose download failed or whose media cleanup
// removed, the states an administrator may want to resolve now.
func recoverable(config *feed.Config, episode *model.Episode) error {
	switch {
	case model.IsEpisodePublishable(episode.Status):
		return &AudioRequestError{Message: "this episode is downloaded; reprocess it to replace its media"}
	case episode.Status != model.EpisodeError && episode.Status != model.EpisodeCleaned:
		return &AudioRequestError{Message: "only an episode whose download failed or was cleaned can be recovered; the next update downloads this one"}
	case episode.VideoURL == "":
		return &AudioRequestError{Message: "this episode has no media address to download from"}
	}
	if filter := matchFiltersWithDecision(episode, &config.Filters); !filter.Matched {
		return &AudioRequestError{Message: "the feed's filters now exclude this episode: " + filter.Reason}
	}
	if providerReportsAccessLevel(config) && episode.AccessLevel != model.AccessPublic {
		return &AudioRequestError{Message: "run a feed update to verify this episode's access and the current session's entitlement before downloading it"}
	}
	return nil
}

// recoveryToken covers the feed's settings, the whole stored episode and the preview, so a change
// to any of them between preview and apply is refused.
func recoveryToken(config *feed.Config, episode *model.Episode, preview RecoveryPreview) (string, error) {
	preview.Token = ""
	data, err := json.Marshal(struct {
		Config  *feed.Config
		Episode *model.Episode
		Preview RecoveryPreview
	}{config, episode, preview})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func (u *Manager) checkRecoveryToken(ctx context.Context, req SignatureJobRequest) error {
	if req.EpisodeID == "" {
		return &AudioRequestError{Message: "choose an episode to recover"}
	}
	if req.PreviewToken == "" {
		return &AudioRequestError{Message: "review the recovery preview before starting"}
	}
	preview, err := u.PreviewRecovery(ctx, req.FeedID, req.EpisodeID)
	if err != nil {
		return err
	}
	if preview.Token != req.PreviewToken {
		return ErrRecoveryPreviewStale
	}
	return nil
}

// recoverEpisodeLocked runs the feed run's download step for one episode, as its own execution, and
// then rebuilds the feed XML. It writes only that episode's record and media; the feed record is
// left alone. The caller holds the feed lock.
func (u *Manager) recoverEpisodeLocked(ctx context.Context, feedConfig *feed.Config, episodeID string) (result EpisodeSignatureResult, err error) {
	result = EpisodeSignatureResult{EpisodeID: episodeID, Matches: []SignatureMatch{}}
	if u.restorePaused() {
		return result, ErrRestorePaused
	}
	defer func() {
		if err != nil {
			result.Error = redact.Text(err.Error())
		}
	}()
	episode, err := u.db.GetEpisode(ctx, feedConfig.ID, episodeID)
	if err != nil {
		return result, err
	}
	result.Title = episode.Title

	ctx, executionID := withExecutionID(ctx, feedConfig.ID)
	if u.history != nil {
		if err := u.history.AppendExecutionEvent(ctx, mgmtstore.ExecutionEvent{ExecutionID: executionID, FeedID: feedConfig.ID, Event: "started", Detail: "episode recovery"}); err != nil {
			return result, errors.Wrap(err, "record recovery start")
		}
		defer func() {
			event := mgmtstore.ExecutionEvent{ExecutionID: executionID, FeedID: feedConfig.ID, Event: "succeeded", Detail: "episode recovery"}
			if err != nil {
				event.Event, event.Detail = "failed", "episode recovery failed"
			}
			if recordErr := u.history.AppendExecutionEvent(context.WithoutCancel(ctx), event); recordErr != nil && err == nil {
				err = errors.Wrap(recordErr, "record recovery outcome")
			}
		}()
	}

	originalStatus := episode.Status
	summary, downloadErr := u.downloadEpisodes(ctx, feedConfig, []*model.Episode{episode})
	if downloadErr != nil {
		if restoreErr := u.restoreCleanedStatus(feedConfig.ID, episodeID, originalStatus); restoreErr != nil {
			return result, errors.Wrapf(downloadErr, "recovery failed and the cleaned state could not be restored: %v", restoreErr)
		}
		return result, downloadErr
	}
	stored, err := u.db.GetEpisode(ctx, feedConfig.ID, episodeID)
	if err != nil {
		return result, err
	}
	if summary.Failed > 0 {
		if restoreErr := u.restoreCleanedStatus(feedConfig.ID, episodeID, originalStatus); restoreErr != nil {
			return result, errors.Wrap(restoreErr, "restore cleaned state after failed recovery")
		}
		return result, errors.Errorf("recovery failed: %s", stored.LastError)
	}
	result.Applied, result.SizeBytes = true, stored.Size
	if err := u.publicationService().PublishEpisodeXML(ctx, feedConfig, episodeID); err != nil {
		result.Warnings = append(result.Warnings, "the feed XML could not be rebuilt; it updates on the next run: "+err.Error())
	}
	return result, nil
}

// restoreCleanedStatus keeps an episode cleaned when its recovery download fails without restoring
// its media. Failure details and the history attempt stay recorded.
func (u *Manager) restoreCleanedStatus(feedID, episodeID string, originalStatus model.EpisodeStatus) error {
	if originalStatus != model.EpisodeCleaned {
		return nil
	}
	return u.db.UpdateEpisode(feedID, episodeID, func(episode *model.Episode) error {
		if !model.IsEpisodePublishable(episode.Status) {
			episode.Status = model.EpisodeCleaned
		}
		return nil
	})
}
