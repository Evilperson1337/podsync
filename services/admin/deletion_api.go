package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/recovery"
	"github.com/mxpv/podsync/pkg/safeguard"
	"github.com/mxpv/podsync/services/update"
)

// FeedDeletion permanently deletes retired feeds (decision 0018). DeleteFeed recomputes the plan
// when it runs and changes nothing unless accept approves that plan.
type FeedDeletion interface {
	DeletionPlan(ctx context.Context, id string) (FeedDeletionPlan, error)
	DeleteFeed(ctx context.Context, id string, accept func(FeedDeletionPlan) error) (FeedDeletionResult, error)
}

// Refusals and failures of a FeedDeletion, besides sql.ErrNoRows and the mgmtstore lifecycle errors.
var (
	// ErrDeletionNeedsVault: no Recovery Vault is configured, so no backup can precede the deletion.
	ErrDeletionNeedsVault = errors.New("permanent deletion needs the Recovery Vault")
	// ErrFeedUpdating: an update that started before retirement is still running.
	ErrFeedUpdating = errors.New("an update of the feed is still running")
	// ErrDeletionBackup: the backup made before the deletion failed, so nothing was deleted.
	ErrDeletionBackup = errors.New("the backup before deletion failed")
	// ErrDeletionIncomplete: the deletion started and stopped partway. Running it again finishes it.
	ErrDeletionIncomplete = errors.New("feed deletion stopped partway")
)

// FeedDeletionPlan is the dry-run plan of a permanent deletion: everything it removes.
type FeedDeletionPlan struct {
	Feed mgmtstore.FeedLifecycle `json:"feed"`
	// Backup is the newest Recovery Vault backup made after the feed was retired. Nil means the
	// deletion creates one first.
	Backup   *recovery.Backup      `json:"backup"`
	Files    []update.FeedFile     `json:"files"`
	Bytes    int64                 `json:"bytes"`
	Episodes int                   `json:"episodes"`
	Records  mgmtstore.FeedRecords `json:"records"`
	// Findings are the shared storage classification for this feed and its objects.
	Findings []archive.Finding `json:"findings"`
	// Blockers lists every active job, shared, protected, staged or unknown object that must be
	// resolved before the deletion can run.
	Blockers []DeletionBlocker `json:"blockers"`
}

// DeletionBlocker is one reason permanent deletion is refused.
type DeletionBlocker struct {
	Kind      string `json:"kind"`
	Message   string `json:"message"`
	Name      string `json:"name,omitempty"`
	EpisodeID string `json:"episode_id,omitempty"`
	Title     string `json:"title,omitempty"`
}

// DeletionBlockedError refuses a deletion whose recomputed plan has blockers. Nothing is changed.
type DeletionBlockedError struct {
	Blockers []DeletionBlocker
}

func (e *DeletionBlockedError) Error() string {
	return "deletion blocked: " + strings.Join(e.Messages(), " ")
}

// Messages returns each blocker's user-facing message.
func (e *DeletionBlockedError) Messages() []string {
	messages := make([]string, 0, len(e.Blockers))
	for _, blocker := range e.Blockers {
		messages = append(messages, blocker.Message)
	}
	return messages
}

// FeedDeletionResult is what a finished deletion removed.
type FeedDeletionResult struct {
	FeedID   string `json:"feed_id"`
	BackupID string `json:"backup_id"`
	Files    int    `json:"files"`
	Bytes    int64  `json:"bytes"`
	Episodes int    `json:"episodes"`
	// RuntimeWarning is set when the feed is deleted but the running schedule was not reloaded.
	RuntimeWarning string `json:"runtime_warning,omitempty"`
}

// deletionPlan is the plan as the API shows it: with its effects in words, sealed so that running
// it needs the token and the feed ID typed.
type deletionPlan struct {
	FeedDeletionPlan
	Effects []string `json:"effects"`
	safeguard.Seal
}

func sealDeletion(plan FeedDeletionPlan) (deletionPlan, error) {
	if plan.Findings == nil {
		plan.Findings = []archive.Finding{}
	}
	if plan.Blockers == nil {
		plan.Blockers = []DeletionBlocker{}
	}
	sealed := deletionPlan{FeedDeletionPlan: plan, Effects: deletionEffects(plan)}
	var err error
	sealed.Seal, err = safeguard.Typed(struct {
		Plan    FeedDeletionPlan
		Effects []string
	}{plan, sealed.Effects}, plan.Feed.ID)
	return sealed, err
}

func deletionEffects(plan FeedDeletionPlan) []string {
	var effects []string
	if plan.Feed.Deleting() {
		effects = append(effects, "A deletion of this feed stopped partway. Confirming finishes it; the feed can no longer be restored.")
	}
	if plan.Backup == nil {
		effects = append(effects, "No Recovery Vault backup was made since the feed was retired, so one is created first. If the backup fails, nothing is deleted.")
	} else {
		effects = append(effects, "Backup "+plan.Backup.ID+", made after the feed was retired, keeps its settings and management records.")
	}
	effects = append(effects,
		fmt.Sprintf("%d files (%d bytes) are deleted from storage: the published RSS, the media and everything else in the feed's folder. Backups do not hold media, so these files cannot be restored.", len(plan.Files), plan.Bytes),
		fmt.Sprintf("%d episode records are deleted from the episode database. Backups do not hold them either.", plan.Episodes),
		"The feed, its settings and the management records listed are removed. Its event history stays, and a feed_deleted event is recorded.",
		"The feed leaves the running configuration and the schedule. Other feeds, their files and their records are not touched.",
	)
	return effects
}

func (s *Server) registerDeletionRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/feeds/{id}/deletion-plan", s.handleDeletionPlan)
	mux.HandleFunc("POST /api/v1/feeds/{id}/delete", s.handleDeleteFeed)
}

func (s *Server) handleDeletionPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := s.opts.Deletion.DeletionPlan(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDeletionError(w, r, err)
		return
	}
	sealed, err := sealDeletion(plan)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, sealed)
}

// handleDeleteFeed runs a permanent deletion behind the shared safeguard: the plan's token and the
// feed ID typed. It holds the Recovery Vault's operation key, so it never runs beside a backup,
// rehearsal or restore, and a restore cannot start while it runs.
func (s *Server) handleDeleteFeed(w http.ResponseWriter, r *http.Request) {
	var req safeguard.Request
	if !decodeBody(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	spec := operation.Spec{Kind: "feed-deletion", Label: "Delete feed " + id, FeedID: id, Owner: UserFromContext(r.Context())}
	op, started := s.ops.Join("recovery-vault", spec)
	if !started {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindConflict, Message: "Another Recovery Vault operation is running: " + op.Label + ". Try again when it finishes. Nothing was changed."})
		return
	}
	logTransition(op.ID, s.ops.Running(op.ID))
	var seal safeguard.Seal
	// A closed connection must not stop a deletion halfway.
	result, err := s.opts.Deletion.DeleteFeed(context.WithoutCancel(r.Context()), id, func(plan FeedDeletionPlan) error {
		sealed, err := sealDeletion(plan)
		seal = sealed.Seal
		if err != nil {
			return err
		}
		return seal.Check(req)
	})
	if refusal := safeguardRefusal(seal, err); refusal != nil {
		s.ops.Discard(op.ID)
		apierror.Write(w, r, refusal)
		return
	}
	if err != nil {
		if errors.Is(err, ErrDeletionBackup) || errors.Is(err, ErrDeletionIncomplete) {
			log.WithError(err).WithFields(log.Fields{"feed": id, "operation": op.ID}).Error("feed deletion failed")
			logTransition(op.ID, s.ops.Fail(op.ID, deletionFailure(err).Message))
		} else {
			s.ops.Discard(op.ID)
		}
		writeDeletionError(w, r, err)
		return
	}
	logTransition(op.ID, s.ops.Succeed(op.ID))
	log.WithFields(log.Fields{"user": spec.Owner, "feed": id, "backup": result.BackupID, "files": result.Files, "episodes": result.Episodes}).Warn("admin: feed permanently deleted")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, result)
}

// deletionFailure words a failure after the confirmation, or returns nil for a refusal.
func deletionFailure(err error) *apierror.Error {
	switch {
	case errors.Is(err, ErrDeletionBackup):
		return &apierror.Error{Kind: apierror.KindInternal, Message: "The Recovery Vault backup failed, so nothing was deleted. Check the server log."}
	case errors.Is(err, ErrDeletionIncomplete):
		return &apierror.Error{Kind: apierror.KindInternal, Message: "The deletion stopped partway. The feed stays retired and can no longer be restored; open its deletion plan again and confirm to finish it."}
	}
	return nil
}

func writeDeletionError(w http.ResponseWriter, r *http.Request, err error) {
	if failure := deletionFailure(err); failure != nil {
		apierror.Write(w, r, failure)
		return
	}
	var blocked *DeletionBlockedError
	if errors.As(err, &blocked) {
		message := "Deletion is blocked. Nothing was changed. Resolve these first: " + strings.Join(blocked.Messages(), " ")
		apierror.Write(w, r, apierror.Conflict(message, ""))
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."})
	case errors.Is(err, mgmtstore.ErrFeedNotRetired):
		apierror.Write(w, r, apierror.Conflict("Retire this feed in Sunset Desk before deleting it. Nothing was changed.", ""))
	case errors.Is(err, mgmtstore.ErrRevisionConflict):
		apierror.Write(w, r, apierror.Conflict("The feed changed since the plan was shown. Review it again. Nothing was changed.", ""))
	case errors.Is(err, ErrFeedUpdating):
		apierror.Write(w, r, apierror.Conflict("An update of this feed is still finishing. Try again when it ends. Nothing was changed.", ""))
	case errors.Is(err, ErrDeletionNeedsVault):
		apierror.Write(w, r, apierror.Invalid("Configure the Recovery Vault first: deletion needs a backup made after the feed was retired. Nothing was changed.", map[string]string{"recovery": "not configured"}))
	default:
		writeArchiveError(w, r, err)
	}
}
