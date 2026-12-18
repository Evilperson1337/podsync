package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/services/update"
)

// SignatureJobs checks episodes for signature clips and applies signature rules in the background;
// *update.Manager implements it.
type SignatureJobs interface {
	StartSignatureJob(req update.SignatureJobRequest) (update.SignatureJob, error)
	SignatureJob(id string) (update.SignatureJob, bool)
	SignatureJobs(feedID string) []update.SignatureJob
	CancelSignatureJob(id string) bool
}

type ReprocessPreviews interface {
	PreviewReprocess(context.Context, string, string) (update.ReprocessPreview, error)
}

// RecoveryPreviews previews the recovery of one failed episode; the recover job applies it.
type RecoveryPreviews interface {
	PreviewRecovery(context.Context, string, string) (update.RecoveryPreview, error)
}

// EpisodeSummary is one episode in the episode list.
type EpisodeSummary struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	PubDate     time.Time `json:"pub_date"`
	Duration    int64     `json:"duration"`
	Size        int64     `json:"size"`
	Status      string    `json:"status"`
	Downloaded  bool      `json:"downloaded"`
	AccessLevel string    `json:"access_level,omitempty"`
	ReasonCode  string    `json:"reason_code,omitempty"`
}

func (s *Server) registerSignatureRoutes(mux *routeMux) {
	if _, ok := s.opts.Signatures.(ReprocessPreviews); ok {
		mux.HandleFunc("GET /api/feeds/{id}/reprocess-preview", s.handleReprocessPreview)
	}
	if _, ok := s.opts.Signatures.(RecoveryPreviews); ok {
		mux.HandleFunc("GET /api/v1/feeds/{id}/episodes/{episode}/recovery-preview", s.handleRecoveryPreview)
	}
	mux.HandleFunc("GET /api/feeds/{id}/signature-jobs", s.handleSignatureJobs)
	mux.HandleFunc("POST /api/feeds/{id}/signature-jobs", s.handleStartSignatureJob)
	mux.HandleFunc("GET /api/signature-jobs/{job}", s.handleSignatureJob)
	mux.HandleFunc("POST /api/signature-jobs/{job}/cancel", s.handleCancelSignatureJob)
}

func (s *Server) handleReprocessPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := s.opts.Signatures.(ReprocessPreviews).PreviewReprocess(r.Context(), r.PathValue("id"), r.URL.Query().Get("episode_id"))
	if err != nil {
		var request *update.AudioRequestError
		switch {
		case errors.Is(err, model.ErrNotFound):
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed or episode not found."})
		case errors.As(err, &request):
			apierror.Write(w, r, apierror.Invalid(request.Message, nil))
		default:
			apierror.Write(w, r, err)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, preview)
}

// handleRecoveryPreview shows what recovering one failed episode would change. The current error
// text can quote a request URL, so its query is removed.
func (s *Server) handleRecoveryPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := s.opts.Signatures.(RecoveryPreviews).PreviewRecovery(r.Context(), r.PathValue("id"), r.PathValue("episode"))
	if err != nil {
		var request *update.AudioRequestError
		switch {
		case errors.Is(err, model.ErrNotFound):
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed or episode not found."})
		case errors.As(err, &request):
			apierror.Write(w, r, apierror.Invalid(request.Message, nil))
		default:
			apierror.Write(w, r, err)
		}
		return
	}
	preview.Current.LastError = redactURLQueries(preview.Current.LastError)
	preview.Current.Reason = redactURLQueries(preview.Current.Reason)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, preview)
}

// handleEpisodes lists a configured feed's episodes, newest first.
func (s *Server) handleEpisodes(w http.ResponseWriter, r *http.Request) {
	feedID := r.PathValue("id")
	if !s.feedConfigured(feedID) {
		writeError(w, http.StatusNotFound, errors.Wrapf(ErrFeedNotFound, "%q", feedID), nil, nil)
		return
	}
	episodes := []EpisodeSummary{}
	stored, err := s.opts.DB.GetFeed(r.Context(), feedID)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err, nil, nil)
		return
	}
	if stored != nil {
		for _, episode := range stored.Episodes {
			episodes = append(episodes, EpisodeSummary{
				ID:          episode.ID,
				Title:       episode.Title,
				PubDate:     episode.PubDate,
				Duration:    episode.Duration,
				Size:        episode.Size,
				Status:      string(episode.Status),
				Downloaded:  model.IsEpisodePublishable(episode.Status),
				AccessLevel: string(episode.AccessLevel),
				ReasonCode:  episode.ReasonCode,
			})
		}
	}
	sort.Slice(episodes, func(i, j int) bool { return episodes[i].PubDate.After(episodes[j].PubDate) })
	writeJSON(w, map[string]interface{}{"episodes": episodes})
}

func (s *Server) feedConfigured(feedID string) bool {
	return s.feedConfig(feedID) != nil
}

func (s *Server) handleSignatureJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"jobs": s.opts.Signatures.SignatureJobs(r.PathValue("id"))})
}

func (s *Server) handleStartSignatureJob(w http.ResponseWriter, r *http.Request) {
	var req update.SignatureJobRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, errors.Wrap(err, "invalid request"), nil, nil)
		return
	}
	req.FeedID = r.PathValue("id")
	user := UserFromContext(r.Context())
	op := s.ops.Start(operation.Spec{Kind: operation.KindSignatureJob, Label: signatureJobLabel(req), FeedID: req.FeedID, Owner: user})
	req.OnChange = signatureOperation(s.ops, op.ID)
	job, err := s.opts.Signatures.StartSignatureJob(req)
	if err != nil {
		s.ops.Discard(op.ID)
		if errors.Is(err, update.ErrReprocessPreviewStale) {
			apierror.Write(w, r, apierror.Conflict("The reprocess preview changed. Review it again.", ""))
			return
		}
		if errors.Is(err, update.ErrRecoveryPreviewStale) {
			apierror.Write(w, r, apierror.Conflict("The episode changed since the recovery preview. Review it again.", ""))
			return
		}
		if errors.Is(err, update.ErrRestorePaused) {
			apierror.Write(w, r, apierror.Conflict("A restore is in progress. Downloads and jobs are paused until it finishes. Nothing was changed.", ""))
			return
		}
		var request *update.AudioRequestError
		if errors.As(err, &request) {
			apierror.Write(w, r, apierror.Invalid(request.Message, nil))
			return
		}
		status := http.StatusUnprocessableEntity
		switch {
		case errors.Is(err, model.ErrNotFound):
			status = http.StatusNotFound
		case errors.Is(err, update.ErrSignatureJobsBusy):
			status = http.StatusTooManyRequests
		}
		writeError(w, status, err, nil, nil)
		return
	}
	log.WithFields(log.Fields{
		"feed_id": req.FeedID, "kind": req.Kind, "episode_id": req.EpisodeID, "signature": req.Rule.File,
		"job": job.ID, "operation_id": op.ID, "user": user,
	}).Info("signature job requested via the admin interface")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(startedSignatureJob{SignatureJob: job, OperationID: op.ID})
}

// startedSignatureJob is the 202 body of POST /api/feeds/{id}/signature-jobs: the job, and the
// operation that follows it.
type startedSignatureJob struct {
	update.SignatureJob
	OperationID string `json:"operation_id"`
}

var signatureJobVerbs = map[string]string{
	update.SignatureJobCheck:         "Check for signature",
	update.SignatureJobScan:          "Scan for signature",
	update.SignatureJobApply:         "Apply signature rule",
	update.SignatureJobReprocess:     "Reprocess episode",
	update.SignatureJobReprocessFeed: "Reprocess podcast",
	update.SignatureJobRecover:       "Recover episode",
}

func signatureJobLabel(req update.SignatureJobRequest) string {
	verb, ok := signatureJobVerbs[req.Kind]
	if !ok {
		verb = "Signature job"
	}
	if req.EpisodeID != "" {
		return verb + ": " + req.FeedID + "/" + req.EpisodeID
	}
	return verb + ": " + req.FeedID
}

// signatureOperation moves an operation as the signature job it follows changes.
func signatureOperation(ops *operation.Registry, id string) func(update.SignatureJob) {
	return func(job update.SignatureJob) {
		switch job.State {
		case update.SignatureJobRunning:
			if job.Total > 0 {
				logTransition(id, ops.Progress(id, float64(job.Completed)/float64(job.Total)))
			} else {
				logTransition(id, ops.Running(id))
			}
		case update.SignatureJobDone:
			logTransition(id, ops.Succeed(id))
		case update.SignatureJobFailed:
			logTransition(id, ops.Fail(id, job.Error))
		case update.SignatureJobCanceled:
			logTransition(id, ops.Cancel(id))
		}
	}
}

func (s *Server) handleSignatureJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.opts.Signatures.SignatureJob(r.PathValue("job"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("signature job not found"), nil, nil)
		return
	}
	writeJSON(w, job)
}

func (s *Server) handleCancelSignatureJob(w http.ResponseWriter, r *http.Request) {
	if !s.opts.Signatures.CancelSignatureJob(r.PathValue("job")) {
		writeError(w, http.StatusNotFound, errors.New("no queued or running signature job with that ID"), nil, nil)
		return
	}
	writeJSON(w, map[string]bool{"canceled": true})
}
