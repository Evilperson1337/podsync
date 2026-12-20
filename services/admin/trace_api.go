package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/redact"
	"github.com/mxpv/podsync/services/update"
)

// EpisodeHistory is the append-only history the Decision Trace reads; *mgmtstore.Store implements it.
type EpisodeHistory interface {
	EpisodeDecisions(ctx context.Context, feedID, episodeID string) ([]mgmtstore.EpisodeDecision, error)
	EpisodeExecutionEvents(ctx context.Context, feedID, episodeID string) ([]mgmtstore.ExecutionEvent, error)
	EpisodeEvidence(ctx context.Context, feedID, episodeID string) ([]mgmtstore.ExecutionEvidence, error)
	FinishedSignatureJobs(ctx context.Context, feedID string) ([]mgmtstore.FinishedSignatureJob, error)
}

// Trace entry kinds.
const (
	TraceRun      = "run"
	TraceDecision = "decision"
	TraceReview   = "review"
	TraceJob      = "job"
	TraceDownload = "download"
	TraceHook     = "hook"
)

// maxTraceEntries keeps the newest entries. An excluded episode gets a decision on every run, so
// 90 days of hourly runs would otherwise be thousands of entries.
const maxTraceEntries = 200

// TraceEntry is one point in an episode's Decision Trace. Event depends on Kind: a run's
// started, succeeded or failed; a decision's reason code; a review's proposed, approved, rejected
// or pending; a job's final state.
type TraceEntry struct {
	At              time.Time       `json:"at"`
	Kind            string          `json:"kind"`
	Event           string          `json:"event"`
	Reason          string          `json:"reason,omitempty"`
	Detail          string          `json:"detail,omitempty"`
	Source          string          `json:"source,omitempty"`
	ExecutionID     string          `json:"execution_id,omitempty"`
	Field           string          `json:"field,omitempty"`
	Actor           string          `json:"actor,omitempty"`
	JobKind         string          `json:"job_kind,omitempty"`
	FailureCategory string          `json:"failure_category,omitempty"`
	Evidence        *model.Evidence `json:"evidence,omitempty"`
}

// EpisodeTrace is the response of GET /api/v1/feeds/{id}/episodes/{episode}/trace.
type EpisodeTrace struct {
	Entries []TraceEntry `json:"entries"`
	// Truncated is true when older entries were left out.
	Truncated bool `json:"truncated"`
}

// handleEpisodeTrace returns one episode's Decision Trace: the runs that touched it, the decisions
// they made, its metadata reviews, and the finished jobs that worked on it, oldest first.
func (s *Server) handleEpisodeTrace(w http.ResponseWriter, r *http.Request) {
	ctx, feedID, episodeID := r.Context(), r.PathValue("id"), r.PathValue("episode")
	if s.feedConfig(feedID) == nil {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."})
		return
	}
	if _, err := s.opts.DB.GetEpisode(ctx, feedID, episodeID); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Episode not found."})
			return
		}
		apierror.Write(w, r, err)
		return
	}
	events, err := s.opts.History.EpisodeExecutionEvents(ctx, feedID, episodeID)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	decisions, err := s.opts.History.EpisodeDecisions(ctx, feedID, episodeID)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	evidence, err := s.opts.History.EpisodeEvidence(ctx, feedID, episodeID)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	archived, err := s.opts.History.FinishedSignatureJobs(ctx, feedID)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	jobs := make([]update.SignatureJob, 0, len(archived))
	for _, record := range archived {
		var job update.SignatureJob
		if json.Unmarshal(record.Payload, &job) == nil {
			jobs = append(jobs, job)
		}
	}
	var reviews []mgmtstore.Review
	if s.opts.Reviews != nil {
		if reviews, err = s.opts.Reviews.Reviews(ctx, feedID); err != nil {
			apierror.Write(w, r, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, episodeTrace(episodeID, events, decisions, evidence, reviews, jobs))
}

// episodeTrace merges the records into one timeline, oldest first. At the same instant a run's
// start comes first and its outcome last. Only the newest maxTraceEntries are kept.
func episodeTrace(episodeID string, events []mgmtstore.ExecutionEvent, decisions []mgmtstore.EpisodeDecision, evidence []mgmtstore.ExecutionEvidence, reviews []mgmtstore.Review, jobs []update.SignatureJob) EpisodeTrace {
	type ranked struct {
		entry TraceEntry
		rank  int
	}
	var all []ranked
	for _, event := range events {
		rank := 2
		if event.Event == "started" {
			rank = 0
		}
		all = append(all, ranked{TraceEntry{At: event.RecordedAt, Kind: TraceRun, Event: event.Event, Detail: event.Detail, ExecutionID: event.ExecutionID}, rank})
	}
	// EpisodeDecisions is newest first; walking it backwards keeps append order for equal times.
	for i := len(decisions) - 1; i >= 0; i-- {
		d := decisions[i]
		all = append(all, ranked{TraceEntry{At: d.RecordedAt, Kind: TraceDecision, Event: d.ReasonCode, Reason: redact.Text(d.Reason), Source: d.Source, ExecutionID: d.ExecutionID, FailureCategory: d.FailureCategory}, 1})
	}
	for _, record := range evidence {
		var payload model.Evidence
		if json.Unmarshal(record.Payload, &payload) != nil {
			continue
		}
		payload = model.SanitizeEvidence(payload)
		if payload.Kind == "" {
			payload.Kind = record.Kind
		}
		if payload.Outcome == "" {
			payload.Outcome = record.Outcome
		}
		all = append(all, ranked{TraceEntry{
			At:              record.RecordedAt,
			Kind:            payload.Kind,
			Event:           payload.Outcome,
			Detail:          payload.Error,
			ExecutionID:     record.ExecutionID,
			FailureCategory: payload.FailureCategory,
			Evidence:        &payload,
		}, 1})
	}
	for _, review := range reviews {
		if review.EpisodeID != episodeID {
			continue
		}
		all = append(all, ranked{TraceEntry{At: review.ProposedAt, Kind: TraceReview, Event: "proposed", Field: string(review.Field), Detail: review.CandidateValue}, 1})
		if review.DecidedAt != nil {
			all = append(all, ranked{TraceEntry{At: *review.DecidedAt, Kind: TraceReview, Event: review.Status, Field: string(review.Field), Actor: review.DecidedBy}, 1})
		}
	}
	for _, job := range jobs {
		if job.FinishedAt == nil || !jobTouches(job, episodeID) {
			continue
		}
		detail := job.Error
		for _, result := range job.Results {
			if result.EpisodeID == episodeID && result.Error != "" {
				detail = result.Error
			}
		}
		all = append(all, ranked{TraceEntry{At: *job.FinishedAt, Kind: TraceJob, Event: job.State, JobKind: job.Kind, Detail: redact.Text(detail)}, 1})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].entry.At.Equal(all[j].entry.At) {
			return all[i].entry.At.Before(all[j].entry.At)
		}
		return all[i].rank < all[j].rank
	})
	trace := EpisodeTrace{Entries: make([]TraceEntry, 0, len(all))}
	if len(all) > maxTraceEntries {
		all, trace.Truncated = all[len(all)-maxTraceEntries:], true
	}
	for _, item := range all {
		trace.Entries = append(trace.Entries, item.entry)
	}
	return trace
}

func jobTouches(job update.SignatureJob, episodeID string) bool {
	if job.EpisodeID == episodeID {
		return true
	}
	for _, result := range job.Results {
		if result.EpisodeID == episodeID {
			return true
		}
	}
	return false
}
