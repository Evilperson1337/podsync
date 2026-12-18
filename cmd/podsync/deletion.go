package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/recovery"
	"github.com/mxpv/podsync/services/admin"
	"github.com/mxpv/podsync/services/update"
)

// deletionVault is the part of the Recovery Vault permanent deletion uses.
type deletionVault interface {
	List(context.Context) ([]recovery.Backup, error)
	Create(context.Context) (recovery.Backup, error)
}

// feedData is a feed's data outside the management store (update.Manager).
type feedData interface {
	FeedData(context.Context, string) (update.FeedData, error)
	DeleteFeedData(context.Context, string) error
}

// feedDeletion permanently deletes retired feeds (P7-5). It holds the retirement lock, so it never
// interleaves with a retire, a restore or Reconcile, and it runs in an order that a stop at any
// point leaves recoverable:
//
//  1. recompute the plan and have it accepted;
//  2. make sure a Recovery Vault backup newer than the retirement exists, creating one if not;
//  3. mark the feed deleting (a store commit): it stays retired and can no longer be restored;
//  4. delete its files and episode records;
//  5. delete its management records and record feed_deleted (a store commit);
//  6. drop it from the running configuration, the schedule and the scheduler gate.
//
// A stop between 3 and 5 leaves a retired feed marked deleting. Startup keeps it blocked like any
// retired feed, its plan lists what is left, and confirming that plan runs 4 to 6 (3 changes
// nothing for a deleting feed). A stop after 5 leaves nothing: the next start builds the runtime
// from the store, which no longer has the feed.
type feedDeletion struct {
	lifecycle *retirementController
	vault     deletionVault // nil when no Recovery Vault is configured
	data      feedData
	ops       *operation.Registry
	// reload applies the configuration without the deleted feed (configReloader.Reload).
	reload func(reason string) (feedChanges, error)
}

func (d *feedDeletion) DeletionPlan(ctx context.Context, id string) (admin.FeedDeletionPlan, error) {
	d.lifecycle.mu.Lock()
	defer d.lifecycle.mu.Unlock()
	return d.planLocked(ctx, id)
}

func (d *feedDeletion) planLocked(ctx context.Context, id string) (admin.FeedDeletionPlan, error) {
	state, err := d.lifecycle.store.FeedLifecycle(ctx, id)
	if err != nil {
		return admin.FeedDeletionPlan{}, err
	}
	switch {
	case !state.Retired():
		return admin.FeedDeletionPlan{}, mgmtstore.ErrFeedNotRetired
	case d.vault == nil:
		return admin.FeedDeletionPlan{}, admin.ErrDeletionNeedsVault
	}
	plan := admin.FeedDeletionPlan{
		Feed: state, Findings: []archive.Finding{}, Blockers: []admin.DeletionBlocker{},
	}
	if plan.Backup, err = d.backupSince(ctx, state.RetiredAt); err != nil {
		return admin.FeedDeletionPlan{}, err
	}
	data, err := d.data.FeedData(ctx, id)
	if err != nil {
		return admin.FeedDeletionPlan{}, err
	}
	plan.Files, plan.Bytes, plan.Episodes = data.Files, data.Bytes, data.Episodes
	if data.Findings != nil {
		plan.Findings = data.Findings
	}
	if plan.Records, err = d.lifecycle.store.FeedRecords(ctx, id); err != nil {
		return admin.FeedDeletionPlan{}, err
	}
	plan.Blockers = append(plan.Blockers, d.operationBlockers(id)...)
	plan.Blockers = append(plan.Blockers, findingBlockers(data.Findings)...)
	return plan, nil
}

func (d *feedDeletion) operationBlockers(id string) []admin.DeletionBlocker {
	var unfinished []operation.Operation
	if d.ops != nil {
		unfinished = d.ops.Unfinished()
	}
	blockers := make([]admin.DeletionBlocker, 0, len(unfinished)+1)
	if d.lifecycle.scheduler != nil && d.lifecycle.scheduler.InFlightFeed(id) {
		blockers = append(blockers, admin.DeletionBlocker{
			Kind: "active_update", Message: "An update of this feed is still running. Wait for it to finish before deleting the feed.",
		})
	}
	for _, op := range unfinished {
		kind := string(op.Kind)
		if kind == "feed-deletion" {
			continue
		}
		if strings.HasPrefix(kind, "recovery-") {
			label := op.Label
			if label == "" {
				label = kind
			}
			blockers = append(blockers, admin.DeletionBlocker{
				Kind: "recovery_operation", Message: fmt.Sprintf("Recovery Vault operation %q is still running or queued. Wait for it to finish before deleting the feed.", label),
			})
			continue
		}
		if op.FeedID != id {
			continue
		}
		label := op.Label
		if label == "" {
			label = kind
		}
		blockers = append(blockers, admin.DeletionBlocker{
			Kind: "active_operation", Message: fmt.Sprintf("Operation %q (%s) is %s for this feed. Wait for it to finish before deleting the feed.", label, kind, op.State),
		})
	}
	return blockers
}

func findingBlockers(findings []archive.Finding) []admin.DeletionBlocker {
	blockers := make([]admin.DeletionBlocker, 0, len(findings))
	for _, finding := range archive.BlockingFindings(findings) {
		blocker := admin.DeletionBlocker{Kind: string(finding.Kind), Name: finding.Name, EpisodeID: finding.EpisodeID, Title: finding.Title}
		switch finding.Kind {
		case archive.FindingProtected:
			subject := finding.EpisodeID
			if finding.Title != "" {
				subject = fmt.Sprintf("%s (%s)", finding.Title, finding.EpisodeID)
			}
			blocker.Message = fmt.Sprintf("Media %s of protected or unpublished episode %s is retained. Resolve its protection or unpublish state before deleting the feed.", finding.Name, subject)
		case archive.FindingShared:
			blocker.Message = fmt.Sprintf("Object %s is shared or has ambiguous ownership. Resolve the shared reference before deleting the feed.", finding.Name)
		case archive.FindingStaged:
			blocker.Message = fmt.Sprintf("Temporary staged object %s is an unfinished publish. Finish or remove it before deleting the feed.", finding.Name)
		case archive.FindingUnknown:
			blocker.Message = fmt.Sprintf("Object %s is not classified for this feed. Inspect and resolve it before deleting the feed.", finding.Name)
		default:
			blocker.Message = finding.Reason
		}
		blockers = append(blockers, blocker)
	}
	return blockers
}

func (d *feedDeletion) currentBlockers(ctx context.Context, id string) ([]admin.DeletionBlocker, error) {
	data, err := d.data.FeedData(ctx, id)
	if err != nil {
		return nil, err
	}
	blockers := d.operationBlockers(id)
	blockers = append(blockers, findingBlockers(data.Findings)...)
	return blockers, nil
}

// backupSince returns the newest backup created after retiredAt, or nil when there is none.
func (d *feedDeletion) backupSince(ctx context.Context, retiredAt string) (*recovery.Backup, error) {
	retired, err := time.Parse(time.RFC3339Nano, retiredAt)
	if err != nil {
		return nil, fmt.Errorf("read retirement time: %w", err)
	}
	backups, err := d.vault.List(ctx)
	if err != nil {
		return nil, err
	}
	var newest *recovery.Backup
	for i := range backups {
		if backups[i].CreatedAt.After(retired) && (newest == nil || backups[i].CreatedAt.After(newest.CreatedAt)) {
			newest = &backups[i]
		}
	}
	return newest, nil
}

func (d *feedDeletion) DeleteFeed(ctx context.Context, id string, accept func(admin.FeedDeletionPlan) error) (admin.FeedDeletionResult, error) {
	result, err := d.deleteLocked(ctx, id, accept)
	if err != nil {
		return admin.FeedDeletionResult{}, err
	}
	// The store no longer has the feed, so the reload drops its configuration and schedule entry.
	// Outside the lock, as Reconcile does: a reload may wait on a full update queue.
	if _, err := d.reload("feed deleted"); err != nil {
		result.RuntimeWarning = "The feed was deleted, but the running configuration could not be reloaded. Restart Podsync to drop it from the schedule."
	}
	// The ID is free again: a new feed with it must not start blocked.
	d.lifecycle.scheduler.Restore(id)
	return result, nil
}

func (d *feedDeletion) deleteLocked(ctx context.Context, id string, accept func(admin.FeedDeletionPlan) error) (admin.FeedDeletionResult, error) {
	d.lifecycle.mu.Lock()
	defer d.lifecycle.mu.Unlock()
	plan, err := d.planLocked(ctx, id)
	if err != nil {
		return admin.FeedDeletionResult{}, err
	}
	if err := accept(plan); err != nil {
		return admin.FeedDeletionResult{}, err
	}
	if len(plan.Blockers) > 0 {
		return admin.FeedDeletionResult{}, &admin.DeletionBlockedError{Blockers: plan.Blockers}
	}
	result := admin.FeedDeletionResult{FeedID: id, Files: len(plan.Files), Bytes: plan.Bytes, Episodes: plan.Episodes}
	if plan.Backup != nil {
		result.BackupID = plan.Backup.ID
	} else {
		backup, err := d.vault.Create(ctx)
		if err != nil {
			return admin.FeedDeletionResult{}, fmt.Errorf("%w: %v", admin.ErrDeletionBackup, err)
		}
		result.BackupID = backup.ID
	}
	// Revalidate after the backup and before the store commits the deletion, so a blocker that
	// appeared while the plan was being confirmed cannot start a partial deletion.
	blockers, err := d.currentBlockers(ctx, id)
	if err != nil {
		return admin.FeedDeletionResult{}, err
	}
	if len(blockers) > 0 {
		return admin.FeedDeletionResult{}, &admin.DeletionBlockedError{Blockers: blockers}
	}
	logger := log.WithFields(log.Fields{"feed_id": id, "backup": result.BackupID})
	if _, err := d.lifecycle.store.MarkFeedDeleting(ctx, id, plan.Feed.Revision); err != nil {
		if errors.Is(err, mgmtstore.ErrCommitUncertain) {
			return admin.FeedDeletionResult{}, fmt.Errorf("%w: %v", admin.ErrDeletionIncomplete, err)
		}
		return admin.FeedDeletionResult{}, err
	}
	logger.Warn("permanent feed deletion started")
	if err := d.data.DeleteFeedData(ctx, id); err != nil {
		if errors.Is(err, update.ErrFeedDataBlocked) {
			return admin.FeedDeletionResult{}, err
		}
		return admin.FeedDeletionResult{}, fmt.Errorf("%w: files and episode records: %v", admin.ErrDeletionIncomplete, err)
	}
	if err := d.lifecycle.store.DeleteFeed(ctx, id); err != nil && !d.gone(id) {
		return admin.FeedDeletionResult{}, fmt.Errorf("%w: management records: %v", admin.ErrDeletionIncomplete, err)
	}
	logger.Warn("feed permanently deleted")
	return result, nil
}

// gone reports whether the feed's row is confirmed absent, for a commit whose outcome is uncertain.
func (d *feedDeletion) gone(id string) bool {
	readCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := d.lifecycle.store.FeedLifecycle(readCtx, id)
	return errors.Is(err, sql.ErrNoRows)
}
