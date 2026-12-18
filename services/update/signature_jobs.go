package update

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/audiobookshelf"
	"github.com/mxpv/podsync/pkg/audiosig"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/redact"
)

// Signature job kinds.
const (
	// SignatureJobCheck searches one downloaded episode for a signature clip.
	SignatureJobCheck = "check"
	// SignatureJobScan searches every downloaded episode of a feed for a signature clip.
	SignatureJobScan = "scan"
	// SignatureJobApply re-downloads one episode and trims it with the feed's rules plus the clip.
	SignatureJobApply = "apply"
	// SignatureJobReprocess re-downloads one episode and processes it with the feed's current
	// settings (SponsorBlock, signature rules and silence), without any extra rule.
	SignatureJobReprocess = "reprocess"
	// SignatureJobReprocessFeed replaces every downloaded episode named by a confirmed preview.
	SignatureJobReprocessFeed = "reprocess_feed"
	// SignatureJobRecover downloads one failed episode again, as a feed run would, after a confirmed
	// recovery preview. See RecoveryPreview.
	SignatureJobRecover = "recover"
)

// Signature job states.
const (
	SignatureJobQueued   = "queued"
	SignatureJobRunning  = "running"
	SignatureJobDone     = "done"
	SignatureJobFailed   = "failed"
	SignatureJobCanceled = "canceled"
)

const (
	// maxSignatureJobs bounds the in-memory job history; the oldest finished jobs are dropped.
	maxSignatureJobs = 50
	// signatureJobQueueSize bounds queued jobs. Jobs run one at a time because decoding is CPU-heavy.
	signatureJobQueueSize = 16
)

// ErrSignatureJobsBusy is returned when too many signature jobs are already queued.
var ErrSignatureJobsBusy = errors.New("too many signature jobs are queued; wait for some to finish")

// SignatureJobRequest asks for a signature check, scan or apply on a feed.
type SignatureJobRequest struct {
	Kind         string        `json:"kind"`
	FeedID       string        `json:"feed_id"`
	EpisodeID    string        `json:"episode_id,omitempty"`
	Rule         SignatureRule `json:"rule"`
	PreviewToken string        `json:"preview_token,omitempty"`
	// OnChange, when set, hears every change of the job's state or progress, in order. It is
	// called while the job list is locked, so it must be quick and must not call the Manager.
	OnChange func(SignatureJob) `json:"-"`
}

// SignatureMatch is one occurrence of the clip in an episode, in seconds from the start.
type SignatureMatch struct {
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	Confidence float64 `json:"confidence"`
	PeakRatio  float64 `json:"peak_ratio"`
}

// EpisodeSignatureResult is a job's outcome for one episode.
type EpisodeSignatureResult struct {
	EpisodeID string `json:"episode_id"`
	Title     string `json:"title"`
	// Duration is the length in seconds of the media that was searched (before trimming, for apply).
	Duration float64          `json:"duration"`
	Matches  []SignatureMatch `json:"matches"`
	// RemoveSeconds is how much audio the rule removes (check/scan: would remove; apply: removed).
	RemoveSeconds float64 `json:"remove_seconds"`
	// Applied reports that new media was published (apply only).
	Applied   bool     `json:"applied,omitempty"`
	SizeBytes int64    `json:"size_bytes,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// SignatureJob is a snapshot of a background signature job.
type SignatureJob struct {
	ID         string                   `json:"id"`
	Kind       string                   `json:"kind"`
	FeedID     string                   `json:"feed_id"`
	EpisodeID  string                   `json:"episode_id,omitempty"`
	Rule       SignatureRule            `json:"rule"`
	State      string                   `json:"state"`
	Total      int                      `json:"total"`
	Completed  int                      `json:"completed"`
	Results    []EpisodeSignatureResult `json:"results"`
	Error      string                   `json:"error,omitempty"`
	CreatedAt  time.Time                `json:"created_at"`
	StartedAt  *time.Time               `json:"started_at,omitempty"`
	FinishedAt *time.Time               `json:"finished_at,omitempty"`
}

func (j SignatureJob) finished() bool {
	return j.State == SignatureJobDone || j.State == SignatureJobFailed || j.State == SignatureJobCanceled
}

type signatureJob struct {
	SignatureJob
	// previewToken is the reprocess or recovery preview the job was started from. The job checks it
	// again under the feed lock before it writes anything.
	previewToken string
	ctx          context.Context
	cancel       context.CancelFunc
	onChange     func(SignatureJob)
}

// signatureJobs runs signature jobs on a single lazily started worker, keeping recent history.
type signatureJobs struct {
	once  sync.Once
	mu    sync.Mutex
	jobs  []*signatureJob
	queue chan *signatureJob
}

// FinishedJobStore archives only terminal snapshots. Queued and running jobs stay in memory.
type FinishedJobStore interface {
	SaveFinishedSignatureJob(context.Context, mgmtstore.FinishedSignatureJob) error
	FinishedSignatureJob(context.Context, string) (mgmtstore.FinishedSignatureJob, bool, error)
	FinishedSignatureJobs(context.Context, string) ([]mgmtstore.FinishedSignatureJob, error)
}

// SetFinishedJobStore enables durable history for finished signature jobs.
func (u *Manager) SetFinishedJobStore(store FinishedJobStore) { u.finishedJobs = store }

// StartSignatureJob validates and queues a signature job. Validation errors (unknown feed or
// episode, bad rule, missing clip, unsupported storage) are returned before anything is queued;
// model.ErrNotFound marks a missing feed or episode.
func (u *Manager) StartSignatureJob(req SignatureJobRequest) (SignatureJob, error) {
	if u.restorePaused() {
		return SignatureJob{}, ErrRestorePaused
	}
	feedConfig, ok := u.currentFeeds()[req.FeedID]
	if !ok {
		return SignatureJob{}, errors.Wrapf(model.ErrNotFound, "feed %q", req.FeedID)
	}
	switch req.Kind {
	case SignatureJobCheck, SignatureJobScan, SignatureJobApply, SignatureJobReprocess, SignatureJobReprocessFeed:
	case SignatureJobRecover:
		if err := u.checkRecoveryToken(context.Background(), req); err != nil {
			return SignatureJob{}, err
		}
		return u.queueSignatureJob(req, req.PreviewToken)
	default:
		return SignatureJob{}, errors.Errorf("unknown job kind %q (want check, scan, apply, reprocess or recover)", req.Kind)
	}
	if req.Kind != SignatureJobReprocess && req.Kind != SignatureJobReprocessFeed {
		if _, err := u.signaturePath(feedConfig, req.Rule); err != nil {
			return SignatureJob{}, err
		}
	}
	if req.Kind == SignatureJobCheck || req.Kind == SignatureJobScan {
		if _, ok := u.fs.(*fs.Local); !ok {
			return SignatureJob{}, errors.New("checking downloaded episodes for a clip needs local storage; apply (which re-downloads) still works")
		}
	}
	if req.Kind != SignatureJobScan && req.Kind != SignatureJobReprocessFeed {
		episode, err := u.db.GetEpisode(context.Background(), req.FeedID, req.EpisodeID)
		if err != nil {
			return SignatureJob{}, errors.Wrapf(err, "episode %q", req.EpisodeID)
		}
		if !model.IsEpisodePublishable(episode.Status) {
			return SignatureJob{}, errors.Errorf("episode %q has not been downloaded", req.EpisodeID)
		}
	}
	var preview ReprocessPreview
	if req.Kind == SignatureJobReprocess || req.Kind == SignatureJobReprocessFeed || req.Kind == SignatureJobApply {
		if req.PreviewToken == "" {
			return SignatureJob{}, &AudioRequestError{Message: "review the reprocess preview before starting"}
		}
		episodeID := req.EpisodeID
		if req.Kind == SignatureJobReprocessFeed {
			if episodeID != "" {
				return SignatureJob{}, &AudioRequestError{Message: "a feed reprocess does not take an episode ID"}
			}
		} else if episodeID == "" {
			return SignatureJob{}, &AudioRequestError{Message: "choose an episode to reprocess"}
		}
		var err error
		preview, err = u.PreviewReprocess(context.Background(), req.FeedID, episodeID)
		if err != nil {
			return SignatureJob{}, err
		}
		if preview.Token != req.PreviewToken {
			return SignatureJob{}, ErrReprocessPreviewStale
		}
		if len(preview.Episodes) == 0 {
			return SignatureJob{}, &AudioRequestError{Message: "this feed has no downloaded episodes to reprocess"}
		}
	}
	return u.queueSignatureJob(req, preview.Token)
}

// queueSignatureJob queues a validated request. previewToken is empty for jobs that need no preview.
func (u *Manager) queueSignatureJob(req SignatureJobRequest, previewToken string) (SignatureJob, error) {
	ctx, cancel := context.WithCancel(context.Background())
	job := &signatureJob{
		previewToken: previewToken,
		SignatureJob: SignatureJob{
			ID:        newSignatureJobID(),
			Kind:      req.Kind,
			FeedID:    req.FeedID,
			EpisodeID: req.EpisodeID,
			Rule:      req.Rule,
			State:     SignatureJobQueued,
			Results:   []EpisodeSignatureResult{},
			CreatedAt: time.Now().UTC(),
		},
		ctx:      ctx,
		cancel:   cancel,
		onChange: req.OnChange,
	}

	jobs := &u.jobs
	jobs.once.Do(func() {
		jobs.queue = make(chan *signatureJob, signatureJobQueueSize)
		go u.runSignatureJobs()
	})
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	select {
	case jobs.queue <- job:
	default:
		cancel()
		return SignatureJob{}, ErrSignatureJobsBusy
	}
	jobs.jobs = append(jobs.jobs, job)
	jobs.trimLocked()
	return job.snapshot(), nil
}

// SignatureJob returns a job snapshot by ID.
func (u *Manager) SignatureJob(id string) (SignatureJob, bool) {
	u.jobs.mu.Lock()
	for _, job := range u.jobs.jobs {
		if job.ID == id {
			snapshot := job.snapshot()
			u.jobs.mu.Unlock()
			return snapshot, true
		}
	}
	u.jobs.mu.Unlock()
	if u.finishedJobs != nil {
		archived, ok, err := u.finishedJobs.FinishedSignatureJob(context.Background(), id)
		if err != nil {
			log.WithError(err).Error("failed to read finished signature job")
		} else if ok {
			var job SignatureJob
			if err := json.Unmarshal(archived.Payload, &job); err == nil {
				return job, true
			}
		}
	}
	return SignatureJob{}, false
}

// SignatureJobs returns the recent jobs of a feed, newest first.
func (u *Manager) SignatureJobs(feedID string) []SignatureJob {
	u.jobs.mu.Lock()
	out := []SignatureJob{}
	seen := map[string]bool{}
	for i := len(u.jobs.jobs) - 1; i >= 0; i-- {
		if job := u.jobs.jobs[i]; job.FeedID == feedID {
			out = append(out, job.snapshot())
			seen[job.ID] = true
		}
	}
	u.jobs.mu.Unlock()
	if u.finishedJobs != nil {
		archived, err := u.finishedJobs.FinishedSignatureJobs(context.Background(), feedID)
		if err != nil {
			log.WithError(err).Error("failed to list finished signature jobs")
		} else {
			for _, item := range archived {
				if seen[item.ID] {
					continue
				}
				var job SignatureJob
				if err := json.Unmarshal(item.Payload, &job); err != nil {
					log.WithError(err).WithField("signature_job", item.ID).Warn("could not decode archived signature job")
					continue
				}
				out = append(out, job)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// CancelSignatureJob cancels a queued or running job; it reports false for an unknown or finished job.
func (u *Manager) CancelSignatureJob(id string) bool {
	u.jobs.mu.Lock()
	for _, job := range u.jobs.jobs {
		if job.ID != id || job.finished() {
			continue
		}
		job.cancel()
		if job.State == SignatureJobQueued {
			job.finish(SignatureJobCanceled, "")
			u.archiveFinishedJob(job.snapshot())
		}
		u.jobs.mu.Unlock()
		return true
	}
	u.jobs.mu.Unlock()
	return false
}

func (j *signatureJob) snapshot() SignatureJob {
	snapshot := j.SignatureJob
	// Copy so callers never share the slice the worker appends to; never nil, so JSON has [].
	snapshot.Results = append(make([]EpisodeSignatureResult, 0, len(j.Results)), j.Results...)
	return snapshot
}

func (j *signatureJob) finish(state string, message string) {
	now := time.Now().UTC()
	j.State, j.Error, j.FinishedAt = state, message, &now
	j.changed()
}

// changed tells the job's OnChange about its current state. The caller holds the job list lock.
func (j *signatureJob) changed() {
	if j.onChange != nil {
		j.onChange(j.snapshot())
	}
}

func (s *signatureJobs) trimLocked() {
	for len(s.jobs) > maxSignatureJobs {
		dropped := false
		for i, job := range s.jobs {
			if job.finished() {
				s.jobs = append(s.jobs[:i], s.jobs[i+1:]...)
				dropped = true
				break
			}
		}
		if !dropped {
			return
		}
	}
}

func (u *Manager) runSignatureJobs() {
	for job := range u.jobs.queue {
		u.jobs.mu.Lock()
		if job.finished() {
			u.jobs.mu.Unlock()
			continue
		}
		now := time.Now().UTC()
		job.State, job.StartedAt = SignatureJobRunning, &now
		job.changed()
		u.jobs.mu.Unlock()

		err := u.runSignatureJob(job)

		u.jobs.mu.Lock()
		switch {
		case job.ctx.Err() != nil:
			job.finish(SignatureJobCanceled, "")
		case err != nil:
			job.finish(SignatureJobFailed, err.Error())
		default:
			job.finish(SignatureJobDone, "")
		}
		finished := job.snapshot()
		u.archiveFinishedJob(finished)
		u.jobs.mu.Unlock()
		job.cancel()
	}
}

func (u *Manager) archiveFinishedJob(job SignatureJob) {
	if u.finishedJobs == nil || job.FinishedAt == nil {
		return
	}
	payload, err := json.Marshal(job)
	if err != nil {
		log.WithError(err).WithField("signature_job", job.ID).Error("failed to encode finished signature job")
		return
	}
	if err := u.finishedJobs.SaveFinishedSignatureJob(context.Background(), mgmtstore.FinishedSignatureJob{ID: job.ID, FeedID: job.FeedID, FinishedAt: *job.FinishedAt, Payload: payload}); err != nil {
		log.WithError(err).WithField("signature_job", job.ID).Error("failed to archive finished signature job")
	}
}

func (u *Manager) runSignatureJob(job *signatureJob) error {
	logger := log.WithFields(log.Fields{"feed_id": job.FeedID, "signature_job": job.ID, "kind": job.Kind, "rule_file": job.Rule.File})
	feedConfig, ok := u.currentFeeds()[job.FeedID]
	if !ok {
		return errors.Errorf("feed %q is no longer configured", job.FeedID)
	}
	if job.Kind == SignatureJobRecover {
		unlock := u.lockFeed(job.FeedID)
		defer unlock()
		current, err := u.PreviewRecovery(job.ctx, job.FeedID, job.EpisodeID)
		if err != nil {
			return err
		}
		if current.Token != job.previewToken {
			return ErrRecoveryPreviewStale
		}
		u.setJobTotal(job, 1)
		result, err := u.recoverEpisodeLocked(job.ctx, feedConfig, job.EpisodeID)
		u.addJobResult(job, result)
		return err
	}
	if job.Kind == SignatureJobReprocessFeed || job.Kind == SignatureJobReprocess || job.Kind == SignatureJobApply {
		unlock := u.lockFeed(job.FeedID)
		defer unlock()
		current, err := u.PreviewReprocess(job.ctx, job.FeedID, job.EpisodeID)
		if err != nil {
			return err
		}
		if current.Token != job.previewToken {
			return ErrReprocessPreviewStale
		}
		if job.Kind == SignatureJobReprocessFeed {
			u.setJobTotal(job, len(current.Episodes))
			var firstErr error
			for _, planned := range current.Episodes {
				if err := job.ctx.Err(); err != nil {
					return err
				}
				result, err := u.applySignatureLocked(job.ctx, feedConfig, planned.ID, SignatureRule{}, logger)
				u.addJobResult(job, result)
				if err != nil && firstErr == nil {
					firstErr = err
				}
			}
			return firstErr
		}
		u.setJobTotal(job, 1)
		result, err := u.applySignatureLocked(job.ctx, feedConfig, job.EpisodeID, job.Rule, logger)
		u.addJobResult(job, result)
		return err
	}
	var episodes []*model.Episode
	if job.Kind == SignatureJobCheck {
		episode, err := u.db.GetEpisode(job.ctx, job.FeedID, job.EpisodeID)
		if err != nil {
			return err
		}
		episodes = []*model.Episode{episode}
	} else {
		if err := u.db.WalkEpisodes(job.ctx, job.FeedID, func(episode *model.Episode) error {
			if model.IsEpisodePublishable(episode.Status) {
				episodes = append(episodes, episode)
			}
			return nil
		}); err != nil {
			return err
		}
		sort.Slice(episodes, func(i, j int) bool { return episodes[i].PubDate.After(episodes[j].PubDate) })
	}
	u.setJobTotal(job, len(episodes))
	for _, episode := range episodes {
		if job.ctx.Err() != nil {
			return job.ctx.Err()
		}
		u.addJobResult(job, u.checkSignature(job.ctx, feedConfig, episode, job.Rule, logger))
	}
	return nil
}

func (u *Manager) setJobTotal(job *signatureJob, total int) {
	u.jobs.mu.Lock()
	defer u.jobs.mu.Unlock()
	job.Total = total
	job.changed()
}

func (u *Manager) addJobResult(job *signatureJob, result EpisodeSignatureResult) {
	u.jobs.mu.Lock()
	defer u.jobs.mu.Unlock()
	job.Results = append(job.Results, result)
	job.Completed++
	job.changed()
}

// signaturePath validates rule and resolves its clip to an existing, non-empty file.
func (u *Manager) signaturePath(feedConfig *feed.Config, rule SignatureRule) (string, error) {
	if err := rule.Validate(); err != nil {
		return "", errors.Wrap(err, "invalid rule")
	}
	path := SignatureFilePath(u.sigDir, feedConfig.ID, rule.File)
	if path == "" {
		return "", errors.New("the signature file is relative but no signatures root is configured")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", errors.Wrapf(err, "signature file %q", rule.File)
	}
	if info.Size() == 0 {
		return "", errors.Errorf("signature file %q is empty", rule.File)
	}
	return path, nil
}

// checkSignature searches one stored episode for the rule's clip and reports what the rule would
// remove. Episodes already trimmed by this clip when they were downloaded no longer contain it.
func (u *Manager) checkSignature(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, rule SignatureRule, logger log.FieldLogger) EpisodeSignatureResult {
	result := EpisodeSignatureResult{EpisodeID: episode.ID, Title: episode.Title, Matches: []SignatureMatch{}}
	sigPath, err := u.signaturePath(feedConfig, rule)
	if err != nil {
		result.Error = redact.Text(err.Error())
		return result
	}
	local, ok := u.fs.(*fs.Local)
	if !ok {
		result.Error = "checking downloaded episodes needs local storage"
		return result
	}
	mediaPath := filepath.Join(local.RootDir(), feedConfig.ID, feed.EpisodeName(feedConfig, episode))
	if _, err := os.Stat(mediaPath); err != nil {
		result.Error = redact.Text(fmt.Sprintf("downloaded media is not available: %v", err))
		return result
	}

	analysis, err := audiosig.AnalyzeInput(ctx, mediaPath, signatureDetectionConfig())
	if err != nil {
		result.Error = redact.Text(fmt.Sprintf("could not decode the episode: %v", err))
		return result
	}
	inputDur := analysis.Duration()
	result.Duration = inputDur.Seconds()
	found, err := detectRule(ctx, analysis.WithThresholds(float64(rule.MinScore), float64(rule.MinPeakRatio)), sigPath, rule.MaxMatchCount())
	if err != nil {
		result.Error = redact.Text(fmt.Sprintf("detection failed: %v", err))
		return result
	}
	matched := make([]matchedRule, 0, len(found))
	for _, match := range found {
		result.Matches = append(result.Matches, SignatureMatch{
			Start:      match.SignatureStart.Seconds(),
			End:        match.SignatureEnd.Seconds(),
			Confidence: match.ConfidenceScore,
			PeakRatio:  match.PeakRatio,
		})
		matched = append(matched, matchedRule{rule: rule, result: match})
	}
	if len(matched) > 0 && inputDur > 0 {
		var kept time.Duration
		for _, keep := range buildTrimPlan(inputDur, matched, logger) {
			kept += keep.end - keep.start
		}
		result.RemoveSeconds = (inputDur - kept).Seconds()
	}
	return result
}

// applySignature re-downloads an episode from its source and processes it like a new download with
// the feed's signature rules plus rule, replacing the published media. On failure the existing
// media is left as it was. It holds the feed lock so it never overlaps an update of the same feed.
func (u *Manager) applySignatureLocked(ctx context.Context, feedConfig *feed.Config, episodeID string, rule SignatureRule, logger log.FieldLogger) (EpisodeSignatureResult, error) {
	if u.restorePaused() {
		return EpisodeSignatureResult{EpisodeID: episodeID, Matches: []SignatureMatch{}}, ErrRestorePaused
	}
	if executionIDFromContext(ctx) == "" {
		ctx, _ = withExecutionID(ctx, feedConfig.ID)
	}
	result := EpisodeSignatureResult{EpisodeID: episodeID, Matches: []SignatureMatch{}}

	episode, err := u.db.GetEpisode(ctx, feedConfig.ID, episodeID)
	if err != nil {
		result.Error = redact.Text(err.Error())
		return result, err
	}
	result.Title = episode.Title
	fail := func(err error) (EpisodeSignatureResult, error) {
		result.Error = redact.Text(err.Error())
		return result, err
	}

	processing := feedConfig
	if rule.File != "" {
		if processing, err = u.withExtraSignatureRule(feedConfig, rule); err != nil {
			return fail(err)
		}
	}
	logger = logger.WithField("episode_id", episode.ID)
	logger.Info("re-downloading episode to apply a signature rule")
	downloadEvidence := u.downloadEvidence(processing, episode)
	tempFile, err := u.downloader.Download(ctx, processing, episode)
	if err != nil {
		u.recordEvidence(ctx, feedConfig.ID, episode.ID, downloadFailureEvidence(downloadEvidence, err, model.ReasonDownloadFailed, classifyFailure(err)))
		return fail(errors.Wrap(err, "re-download failed"))
	}
	u.recordEvidence(ctx, feedConfig.ID, episode.ID, downloadSuccessEvidence(downloadEvidence))
	defer tempFile.Close()
	if named, ok := tempFile.(interface{ Name() string }); ok {
		result.Duration = resultDurationOrZero(ctx, named.Name(), logger).Seconds()
	}

	trimmed, cleanup, trimRecord, err := u.trimEpisodeWithRecord(ctx, processing, episode, tempFile)
	if err != nil {
		return fail(errors.Wrap(err, "trim failed"))
	}
	if cleanup != nil {
		defer cleanup()
	}
	newDuration := result.Duration
	if named, ok := trimmed.(interface{ Name() string }); ok {
		if d := resultDurationOrZero(ctx, named.Name(), logger); d > 0 {
			newDuration = d.Seconds()
		}
	}

	episodeName := feed.EpisodeName(feedConfig, episode)
	mediaPath := fmt.Sprintf("%s/%s", feedConfig.ID, episodeName)
	// An Audiobookshelf hardlink points at the old file; it can only be removed (verified as
	// Podsync's link) while that file is still in place, so drop it before publishing.
	unlinked := u.unlinkFromAudiobookshelf(feedConfig, episode, episodeName, &result)
	published, err := fs.NewPublisher(u.fs).Publish(ctx, mediaPath, trimmed, fs.PublishOptions{MinSize: 1})
	if err != nil {
		if unlinked {
			u.exportToAudiobookshelf(ctx, feedConfig, episode, episodeName)
		}
		return fail(errors.Wrap(err, "failed to publish the new media"))
	}
	result.Applied, result.SizeBytes = true, published.Size
	if result.Duration > 0 && newDuration > 0 {
		result.RemoveSeconds = result.Duration - newDuration
	}

	u.exportToAudiobookshelf(ctx, feedConfig, episode, episodeName)
	u.runHooks(ctx, feedConfig, episode, "post_episode_download", feedConfig.PostEpisodeDownload, []string{
		"EPISODE_FILE=" + mediaPath,
		"FEED_NAME=" + feedConfig.ID,
		"EPISODE_TITLE=" + episode.Title,
	}, logger)
	if err := u.db.UpdateEpisode(feedConfig.ID, episode.ID, func(existing *model.Episode) error {
		existing.Size = published.Size
		existing.Trim = trimRecord
		if newDuration > 0 {
			existing.Duration = int64(newDuration)
		}
		reason, message := "signature_applied", "episode re-downloaded and trimmed from the admin interface"
		if rule.File == "" {
			reason, message = "reprocessed", "episode re-downloaded and reprocessed with the feed's current settings from the admin interface"
		}
		return u.recordEpisodeDecision(ctx, feedConfig.ID, existing, reason, message, model.DecisionSourceConfiguration,
			map[string]string{"signature": rule.File, "action": rule.Action, "removed_seconds": fmt.Sprintf("%.1f", result.RemoveSeconds)})
	}); err != nil {
		return fail(errors.Wrap(err, "media was replaced but the episode record could not be updated"))
	}
	if err := u.buildXML(ctx, feedConfig); err != nil {
		result.Warnings = append(result.Warnings, "the feed XML could not be rebuilt; it updates on the next run: "+err.Error())
	}
	logger.WithFields(log.Fields{"size": published.Size, "removed_seconds": result.RemoveSeconds}).Info("signature rule applied to episode")
	return result, nil
}

// withExtraSignatureRule returns a copy of feedConfig whose signature rules are the feed's current
// rules (from the configuration or rules.json) plus rule, unless an identical rule is already there.
func (u *Manager) withExtraSignatureRule(feedConfig *feed.Config, rule SignatureRule) (*feed.Config, error) {
	rules, _, _, err := LoadFeedSignatureRules(u.sigDir, feedConfig)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load the feed's signature rules")
	}
	combined := append([]SignatureRule(nil), rules...)
	present := false
	for _, existing := range rules {
		if existing == rule {
			present = true
			break
		}
	}
	if !present {
		combined = append(combined, rule)
	}
	copied := *feedConfig
	copied.SignatureRules = combined
	return &copied, nil
}

// unlinkFromAudiobookshelf removes the episode's Audiobookshelf hardlink before its media is
// replaced, reporting whether a link was removed. Problems become warnings on result: the library
// may keep the old audio, but the episode itself is still updated.
func (u *Manager) unlinkFromAudiobookshelf(feedConfig *feed.Config, episode *model.Episode, episodeName string, result *EpisodeSignatureResult) bool {
	if !u.audiobookshelfEnabled(feedConfig) {
		return false
	}
	source, ok := u.audiobookshelfSource(feedConfig, episodeName)
	if !ok {
		return false
	}
	removed, err := u.abs.Remove(source, feedConfig.Audiobookshelf.Directory, episode.AudiobookshelfLink)
	if err != nil {
		result.Warnings = append(result.Warnings, "Audiobookshelf still has the old audio: "+err.Error())
		return false
	}
	return removed.Status == audiobookshelf.StatusRemoved
}

func newSignatureJobID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("job-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
