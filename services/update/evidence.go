package update

import (
	"context"
	"encoding/json"
	"fmt"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/builder"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/redact"
)

// downloaderEvidence is implemented by a Downloader that can describe the dependency and actual
// arguments it will use. *ytdl.YoutubeDl implements it; fakes may inject their own.
type downloaderEvidence interface {
	DownloadEvidence(*feed.Config, *model.Episode) model.DownloadEvidence
}

// downloadEvidence snapshots the downloader dependency, arguments and effective feed settings
// before a download attempt, with secrets redacted.
func (u *Manager) downloadEvidence(feedConfig *feed.Config, episode *model.Episode) model.DownloadEvidence {
	evidence := model.DownloadEvidence{Settings: downloadSettingsSnapshot(feedConfig, episode)}
	if provider, ok := u.downloader.(downloaderEvidence); ok {
		got := provider.DownloadEvidence(feedConfig, episode)
		evidence.Downloader = got.Downloader
		evidence.Args = got.Args
	} else if u.downloader != nil {
		evidence.Downloader.Binary = fmt.Sprintf("%T", u.downloader)
	}
	return model.SanitizeDownloadEvidence(evidence)
}

func downloadSettingsSnapshot(feedConfig *feed.Config, episode *model.Episode) model.DownloadSettings {
	settings := model.DownloadSettings{
		FeedID:        feedConfig.ID,
		SourceURL:     feedConfig.URL,
		MediaURL:      episode.VideoURL,
		Format:        string(feedConfig.Format),
		Quality:       string(feedConfig.Quality),
		MaxHeight:     feedConfig.MaxHeight,
		YouTubeDLArgs: append([]string(nil), feedConfig.YouTubeDLArgs...),
		Filters: model.FilterSnapshot{
			Title:          feedConfig.Filters.Title,
			NotTitle:       feedConfig.Filters.NotTitle,
			Description:    feedConfig.Filters.Description,
			NotDescription: feedConfig.Filters.NotDescription,
			MinDuration:    feedConfig.Filters.MinDuration,
			MaxDuration:    feedConfig.Filters.MaxDuration,
			MaxAge:         feedConfig.Filters.MaxAge,
			MinAge:         feedConfig.Filters.MinAge,
		},
		PageSize:     feedConfig.PageSize,
		PlaylistSort: string(feedConfig.PlaylistSort),
	}
	if feedConfig.Format == model.FormatCustom {
		settings.CustomFormat = &model.CustomFormatSnapshot{
			YouTubeDLFormat: feedConfig.CustomFormat.YouTubeDLFormat,
			Extension:       feedConfig.CustomFormat.Extension,
		}
	}
	if info, err := builder.ParseURL(feedConfig.URL); err == nil {
		settings.Provider = string(info.Provider)
	}
	return settings
}

func downloadSuccessEvidence(base model.DownloadEvidence) model.Evidence {
	return model.Evidence{
		Kind:       "download",
		Outcome:    "succeeded",
		ReasonCode: "downloaded",
		Download:   &base,
	}
}

func downloadFailureEvidence(base model.DownloadEvidence, err error, reasonCode, category string) model.Evidence {
	return model.Evidence{
		Kind:            "download",
		Outcome:         "failed",
		Error:           redact.Text(err.Error()),
		FailureCategory: category,
		ReasonCode:      reasonCode,
		Download:        &base,
	}
}

// recordEvidence stores best-effort evidence tied to the current execution. A missing or failing
// history store never changes the download or hook outcome.
func (u *Manager) recordEvidence(ctx context.Context, feedID, episodeID string, evidence model.Evidence) {
	if u.history == nil {
		return
	}
	evidence = model.SanitizeEvidence(evidence)
	payload, err := json.Marshal(evidence)
	if err != nil {
		log.WithError(err).WithField("feed_id", feedID).WithField("episode_id", episodeID).Warn("failed to encode execution evidence")
		return
	}
	executionID := executionIDFromContext(ctx)
	if executionID == "" {
		_, executionID = withExecutionID(ctx, feedID)
	}
	record := mgmtstore.ExecutionEvidence{
		ExecutionID: executionID,
		FeedID:      feedID,
		EpisodeID:   episodeID,
		Kind:        evidence.Kind,
		Outcome:     evidence.Outcome,
		Payload:     payload,
	}
	if err := u.history.AppendExecutionEvidence(context.WithoutCancel(ctx), record); err != nil {
		log.WithError(err).WithField("feed_id", feedID).WithField("episode_id", episodeID).WithField("kind", evidence.Kind).Warn("failed to record execution evidence")
	}
}
