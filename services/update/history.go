package update

import (
	"context"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/redact"
)

// HistoryStore keeps execution events, evidence and episode decisions in the management database.
type HistoryStore interface {
	AppendExecutionEvent(context.Context, mgmtstore.ExecutionEvent) error
	AppendEpisodeDecision(context.Context, mgmtstore.EpisodeDecision) error
	AppendExecutionEvidence(context.Context, mgmtstore.ExecutionEvidence) error
}

// SetHistoryStore enables durable execution and decision history.
func (u *Manager) SetHistoryStore(store HistoryStore) { u.history = store }

func (u *Manager) recordEpisodeDecision(ctx context.Context, feedID string, episode *model.Episode, reasonCode, reason, source string, diagnostics map[string]string) error {
	reason = redact.Text(reason)
	if diagnostics != nil {
		sanitized := make(map[string]string, len(diagnostics))
		for key, value := range diagnostics {
			sanitized[key] = redact.Text(value)
		}
		diagnostics = sanitized
	}
	setEpisodeDecision(episode, reasonCode, reason, source, diagnostics)
	if u.history == nil {
		return nil
	}
	executionID := executionIDFromContext(ctx)
	standalone := executionID == ""
	if executionID == "" {
		_, executionID = withExecutionID(ctx, feedID)
	}
	recordCtx := context.WithoutCancel(ctx)
	if standalone {
		if err := u.history.AppendExecutionEvent(recordCtx, mgmtstore.ExecutionEvent{ExecutionID: executionID, FeedID: feedID, Event: "started", Detail: "administrative action"}); err != nil {
			return err
		}
	}
	if err := u.history.AppendEpisodeDecision(recordCtx, mgmtstore.EpisodeDecision{
		ExecutionID:     executionID,
		FeedID:          feedID,
		EpisodeID:       episode.ID,
		ReasonCode:      reasonCode,
		Reason:          reason,
		Source:          source,
		FailureCategory: episode.FailureCategory,
	}); err != nil {
		return err
	}
	if standalone {
		return u.history.AppendExecutionEvent(recordCtx, mgmtstore.ExecutionEvent{ExecutionID: executionID, FeedID: feedID, Event: "succeeded"})
	}
	return nil
}
