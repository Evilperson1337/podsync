package update

import (
	"context"
	"fmt"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/redact"
)

// runHooks runs the feed's hooks one at a time in configuration order. Each run records redacted
// evidence tied to the current execution; a failed hook records a hook_failed episode decision but
// never fails the episode.
func (u *Manager) runHooks(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, list string, hooks []*feed.ExecHook, env []string, logger log.FieldLogger) {
	if u.restorePaused() {
		logger.Warnf("%s hooks skipped while a restore is in progress", list)
		return
	}
	for index, hook := range hooks {
		if u.restorePaused() {
			logger.Warnf("%s hooks skipped from index %d while a restore is in progress", list, index)
			return
		}
		name, mode, shell, timeout := "", "direct", "", 0
		if hook != nil {
			name = hook.Name
			mode = hook.Mode()
			shell = hook.Shell
			timeout = hook.EffectiveTimeout()
		}
		err := hook.Invoke(env)
		outcome := "succeeded"
		failure := ""
		if err != nil {
			outcome = "failed"
			failure = redact.Text(err.Error())
		}
		hookEvidence := &model.HookEvidence{
			List:           list,
			Index:          index,
			Name:           name,
			Mode:           mode,
			Shell:          shell,
			TimeoutSeconds: timeout,
			Outcome:        outcome,
		}
		evidence := model.Evidence{Kind: "hook", Outcome: outcome, Hook: hookEvidence}
		if err != nil {
			logger.Errorf("failed to execute %s hook %d: %s", list, index+1, failure)
			evidence.Error = failure
			evidence.FailureCategory = model.FailureCategoryHook
			evidence.ReasonCode = model.ReasonHookFailed
			hookEvidence.Error = failure
			hookEvidence.FailureCategory = model.FailureCategoryHook
			hookEvidence.ReasonCode = model.ReasonHookFailed
		} else {
			logger.Infof("%s hook %d executed successfully", list, index+1)
		}
		u.recordEvidence(ctx, feedConfig.ID, episode.ID, evidence)
		if err != nil {
			u.recordHookFailure(ctx, feedConfig.ID, episode.ID, list, index, failure)
		}
	}
}

// recordHookFailure appends a hook_failed decision for the current execution without changing the
// episode's own state or reason.
func (u *Manager) recordHookFailure(ctx context.Context, feedID, episodeID, list string, index int, failure string) {
	if u.history == nil {
		return
	}
	executionID := executionIDFromContext(ctx)
	if executionID == "" {
		return
	}
	reason := fmt.Sprintf("%s hook %d failed", list, index+1)
	if failure != "" {
		reason += ": " + failure
	}
	if err := u.history.AppendEpisodeDecision(context.WithoutCancel(ctx), mgmtstore.EpisodeDecision{
		ExecutionID:     executionID,
		FeedID:          feedID,
		EpisodeID:       episodeID,
		ReasonCode:      model.ReasonHookFailed,
		Reason:          redact.Text(reason),
		Source:          model.DecisionSourceError,
		FailureCategory: model.FailureCategoryHook,
	}); err != nil {
		log.WithError(err).WithField("feed_id", feedID).WithField("episode_id", episodeID).Warn("failed to record hook failure decision")
	}
}
