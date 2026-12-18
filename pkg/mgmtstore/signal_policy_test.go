package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/signal"
	"github.com/stretchr/testify/require"
)

func policyStore(t *testing.T, now *time.Time) *Store {
	t.Helper()
	store, _, err := openWith(context.Background(), filepath.Join(t.TempDir(), "management.db"), func() time.Time { return *now })
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func targetCount(t *testing.T, store *Store) int {
	t.Helper()
	var count int
	require.NoError(t, store.db().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM signal_event_targets`).Scan(&count))
	return count
}

func eventCount(t *testing.T, store *Store) int {
	t.Helper()
	var count int
	require.NoError(t, store.db().QueryRowContext(context.Background(), `SELECT COUNT(*) FROM signal_events`).Scan(&count))
	return count
}

func TestSaveSignalRuleRejectsConflictsAtomically(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	base, err := store.SaveSignalRule(ctx, signal.Rule{Name: "base", Types: []signal.Type{signal.UpdateFailed}, FeedID: "one", MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	require.Equal(t, signal.PolicyImmediate, base.Policy)

	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "conflict", Types: []signal.Type{signal.UpdateFailed}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicySuppress})
	var conflict *signal.RuleConflictError
	require.ErrorAs(t, err, &conflict)
	require.ErrorIs(t, err, signal.ErrRuleConflict)
	require.Contains(t, err.Error(), "base")
	require.Contains(t, err.Error(), "Nothing was saved")
	rules, err := store.ListSignalRules(ctx)
	require.NoError(t, err)
	require.Len(t, rules, 1, "a refused conflict stores nothing")

	// Editing the same rule never conflicts with itself.
	edited, err := store.SaveSignalRule(ctx, signal.Rule{ID: base.ID, Name: "base", Types: []signal.Type{signal.UpdateFailed}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicySuppress})
	require.NoError(t, err)
	require.Equal(t, signal.PolicySuppress, edited.Policy)

	// Disabled rules conflict with nothing.
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "draft", Types: []signal.Type{signal.UpdateFailed}, FeedID: "one", MinSeverity: signal.Info, Enabled: false, Policy: signal.PolicyImmediate})
	require.NoError(t, err)
	// Feed-specific versus global is precedence, not a conflict.
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "global", Types: []signal.Type{signal.UpdateFailed}, MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyImmediate})
	require.NoError(t, err)
	// Disjoint reasons do not overlap.
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "reason a", Types: []signal.Type{signal.UpdateSucceeded}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyImmediate, Reason: "a"})
	require.NoError(t, err)
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "reason b", Types: []signal.Type{signal.UpdateSucceeded}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicySuppress, Reason: "b"})
	require.NoError(t, err)

	// An edit that would conflict with another enabled rule is refused and leaves the rule unchanged.
	second, err := store.SaveSignalRule(ctx, signal.Rule{Name: "second", Types: []signal.Type{signal.FeedRetired}, FeedID: "two", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyImmediate})
	require.NoError(t, err)
	other, err := store.SaveSignalRule(ctx, signal.Rule{Name: "other", Types: []signal.Type{signal.UpdateFailed}, FeedID: "two", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyImmediate})
	require.NoError(t, err)
	_, err = store.SaveSignalRule(ctx, signal.Rule{ID: second.ID, Name: "second", Types: []signal.Type{signal.FeedRetired, signal.UpdateFailed}, FeedID: "two", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicySuppress})
	require.ErrorAs(t, err, &conflict)
	require.Contains(t, err.Error(), "other")
	rules, err = store.ListSignalRules(ctx)
	require.NoError(t, err)
	for _, rule := range rules {
		if rule.ID == second.ID {
			require.Equal(t, signal.PolicyImmediate, rule.Policy)
			require.Equal(t, []signal.Type{signal.FeedRetired}, rule.Types)
		}
		if rule.ID == other.ID {
			require.Equal(t, signal.PolicyImmediate, rule.Policy)
		}
	}
}

func TestFeedSpecificPrecedenceAndReasonFilter(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "global suppress", Types: []signal.Type{signal.UpdateFailed}, MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicySuppress})
	require.NoError(t, err)
	specific, err := store.SaveSignalRule(ctx, signal.Rule{Name: "specific", Types: []signal.Type{signal.UpdateFailed}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyImmediate})
	require.NoError(t, err)
	event, err := store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	matches, err := store.MatchedSignalRules(ctx, event.ID)
	require.NoError(t, err)
	require.Equal(t, []signal.Rule{specific}, matches, "the feed-specific rule replaces the global match")

	reasonStore, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = reasonStore.Close() }()
	reasonRule, err := reasonStore.SaveSignalRule(ctx, signal.Rule{Name: "provider", Types: []signal.Type{signal.UpdateFailed}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyImmediate, Reason: "provider_down"})
	require.NoError(t, err)
	other, err := reasonStore.EmitSignalWithReason(ctx, signal.UpdateFailed, "one", "other")
	require.NoError(t, err)
	matches, err = reasonStore.MatchedSignalRules(ctx, other.ID)
	require.NoError(t, err)
	require.Empty(t, matches)
	matching, err := reasonStore.EmitSignalWithReason(ctx, signal.UpdateFailed, "one", "provider_down")
	require.NoError(t, err)
	require.Equal(t, "provider_down", matching.Reason)
	matches, err = reasonStore.MatchedSignalRules(ctx, matching.ID)
	require.NoError(t, err)
	require.Equal(t, []signal.Rule{reasonRule}, matches)
}

func TestSuppressRecordsHistoryAndCooldownSuppressesRepeats(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "quiet", Types: []signal.Type{signal.UpdateSucceeded}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicySuppress})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	event, err := store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	require.Equal(t, 1, eventCount(t, store))
	require.Equal(t, 0, targetCount(t, store))
	matches, err := store.MatchedSignalRules(ctx, event.ID)
	require.NoError(t, err)
	require.Len(t, matches, 1)

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := now
	limited := policyStore(t, &clock)
	_, err = limited.SaveSignalRule(ctx, signal.Rule{Name: "limited", Types: []signal.Type{signal.UpdateSucceeded}, MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyImmediate, CooldownSeconds: 60})
	require.NoError(t, err)
	_, err = limited.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	_, err = limited.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	require.Equal(t, 1, targetCount(t, limited))
	clock = now.Add(30 * time.Second)
	_, err = limited.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	require.Equal(t, 1, targetCount(t, limited), "cooldown suppresses the repeat notification")
	require.Equal(t, 2, eventCount(t, limited), "event history still records the suppressed event")
	_, err = limited.EmitSignal(ctx, signal.UpdateSucceeded, "two")
	require.NoError(t, err)
	require.Equal(t, 2, targetCount(t, limited), "cooldown is per rule, feed and type")
	clock = now.Add(61 * time.Second)
	_, err = limited.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	require.Equal(t, 3, targetCount(t, limited), "delivery resumes after the cooldown window")
}

func TestQuietHoursDelayNonCriticalAndCriticalEventsBypass(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)
	store := policyStore(t, &now)
	settings := signal.DefaultSettings()
	settings.QuietHoursEnabled = true
	require.NoError(t, store.SetSignalSettings(ctx, settings))
	_, err := store.SaveSignalRule(ctx, signal.Rule{Name: "updates", Types: []signal.Type{signal.UpdateSucceeded}, FeedID: "one", MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	_, _, ok, err := store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.False(t, ok, "non-critical delivery waits until quiet hours end")
	deliveries, err := store.ListWebhookDeliveries(ctx, 10)
	require.NoError(t, err)
	require.Len(t, deliveries, 1)
	require.Equal(t, "2026-01-02T07:00:00.000000000Z", deliveries[0].NextAt)
	now = time.Date(2026, 1, 2, 6, 59, 0, 0, time.UTC)
	_, _, ok, err = store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.False(t, ok)
	now = time.Date(2026, 1, 2, 7, 0, 0, 0, time.UTC)
	_, _, ok, err = store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok, "delivery is due when quiet hours end")

	// Critical events bypass suppress, quiet hours, cooldown and incident dedup.
	now = time.Date(2026, 1, 2, 23, 0, 0, 0, time.UTC)
	criticalStore := policyStore(t, &now)
	settings = signal.DefaultSettings()
	settings.QuietHoursEnabled = true
	require.NoError(t, criticalStore.SetSignalSettings(ctx, settings))
	_, err = criticalStore.SaveSignalRule(ctx, signal.Rule{Name: "suppress storage", Types: []signal.Type{signal.StorageNearlyFull}, MinSeverity: signal.Critical, Enabled: true, Policy: signal.PolicySuppress, CooldownSeconds: 3600})
	require.NoError(t, err)
	_, err = criticalStore.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	first, err := criticalStore.EmitSignal(ctx, signal.StorageNearlyFull, "")
	require.NoError(t, err)
	second, err := criticalStore.EmitSignal(ctx, signal.StorageNearlyFull, "")
	require.NoError(t, err)
	require.Equal(t, 2, targetCount(t, criticalStore), "each critical event delivers despite suppress, quiet, cooldown and incident dedup")
	require.Equal(t, 2, eventCount(t, criticalStore))
	require.NoError(t, criticalStore.PrepareWebhookDeliveries(ctx))
	delivery, attempt, ok, err := criticalStore.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Contains(t, []string{first.ID, second.ID}, delivery.Event.ID)
	require.NoError(t, criticalStore.FinishWebhookAttempt(ctx, attempt, true, 200, ""))
	_, attempt, ok, err = criticalStore.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, criticalStore.FinishWebhookAttempt(ctx, attempt, true, 200, ""))
}

func TestCriticalFallbackMissingRuleAndSetting(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := policyStore(t, &now)
	_, err := store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	event, err := store.EmitSignal(ctx, signal.StorageNearlyFull, "")
	require.NoError(t, err)
	require.Equal(t, 1, targetCount(t, store), "critical fallback routes to enabled destinations without a rule")
	matches, err := store.MatchedSignalRules(ctx, event.ID)
	require.NoError(t, err)
	require.Len(t, matches, 1)
	require.Equal(t, "Critical fallback", matches[0].Name)

	settings := signal.DefaultSettings()
	settings.CriticalFallback = false
	require.NoError(t, store.SetSignalSettings(ctx, settings))
	_, err = store.EmitSignal(ctx, signal.StorageNearlyFull, "")
	require.NoError(t, err)
	require.Equal(t, 1, targetCount(t, store), "disabling critical fallback records without a missing-rule route")
	require.Equal(t, 2, eventCount(t, store))

	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "suppress storage", Types: []signal.Type{signal.StorageNearlyFull}, MinSeverity: signal.Critical, Enabled: true, Policy: signal.PolicySuppress})
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.StorageNearlyFull, "")
	require.NoError(t, err)
	require.Equal(t, 2, targetCount(t, store), "critical still bypasses a matching suppress rule when fallback is off")
}

func TestAggregateBatchCoalescesEventsAndCarriesDetails(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := policyStore(t, &now)
	_, err := store.SaveSignalRule(ctx, signal.Rule{Name: "group", Types: []signal.Type{signal.UpdateSucceeded}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyAggregate, GroupWindowSeconds: 60})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	ids := make([]string, 0, 3)
	for i := 0; i < 3; i++ {
		event, err := store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
		require.NoError(t, err)
		ids = append(ids, event.ID)
		now = now.Add(10 * time.Second)
	}
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	_, _, ok, err := store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.False(t, ok, "aggregate is not due inside its grouping window")
	now = time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	delivery, _, ok, err := store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "aggregate", delivery.DeliveryPolicy)
	require.Equal(t, 3, delivery.EventCount)
	require.Len(t, delivery.Event.Events, 3)
	require.Equal(t, "aggregate", delivery.Event.DeliveryPolicy)
	require.Equal(t, 3, delivery.Event.EventCount)
	for _, id := range ids {
		found := false
		for _, item := range delivery.Event.Events {
			if item.ID == id {
				found = true
			}
		}
		require.True(t, found, "event %s is detailed in the aggregate payload", id)
	}
	var deliveries, batches, closed int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_deliveries`).Scan(&deliveries))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batches`).Scan(&batches))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batches WHERE flushed_at <> ''`).Scan(&closed))
	require.Equal(t, 1, deliveries)
	require.Equal(t, 1, batches)
	require.Equal(t, 1, closed)
	require.Equal(t, 3, eventCount(t, store))
}

func TestAggregateBoundaryClosesBatchBeforeOpeningNext(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := policyStore(t, &now)
	_, err := store.SaveSignalRule(ctx, signal.Rule{Name: "group", Types: []signal.Type{signal.UpdateSucceeded}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyAggregate, GroupWindowSeconds: 60})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	now = time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	var batches, deliveries int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batches`).Scan(&batches))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_deliveries`).Scan(&deliveries))
	require.Equal(t, 2, batches)
	require.Equal(t, 1, deliveries, "the due batch is finalized before the boundary event opens the next batch")
	now = time.Date(2026, 1, 1, 12, 2, 0, 0, time.UTC)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_deliveries`).Scan(&deliveries))
	require.Equal(t, 2, deliveries)
}

func TestDailyDigestCoalescesAndDeliversWhenDue(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	store := policyStore(t, &now)
	_, err := store.SaveSignalRule(ctx, signal.Rule{Name: "digest", Types: []signal.Type{signal.UpdateSucceeded, signal.FeedRestored}, FeedID: "one", MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyDigest})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	now = now.Add(time.Hour)
	_, err = store.EmitSignal(ctx, signal.FeedRestored, "one")
	require.NoError(t, err)
	now = now.Add(time.Hour)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	_, _, ok, err := store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.False(t, ok)
	now = time.Date(2026, 1, 2, 8, 0, 0, 0, time.UTC)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	delivery, attempt, ok, err := store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "daily_digest", delivery.DeliveryPolicy)
	require.Equal(t, 3, delivery.EventCount)
	require.Len(t, delivery.Event.Events, 3)
	require.NoError(t, store.FinishWebhookAttempt(ctx, attempt, true, 200, ""))
	require.Equal(t, 3, eventCount(t, store), "no digest event is lost from history")
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	_, _, ok, err = store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.False(t, ok, "a flushed digest is not delivered twice")
}

func TestAggregateOutboxFailureRollsBackBatch(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store := policyStore(t, &now)
	_, err := store.SaveSignalRule(ctx, signal.Rule{Name: "group", Types: []signal.Type{signal.UpdateSucceeded}, MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyAggregate, GroupWindowSeconds: 60})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	_, err = store.db().ExecContext(ctx, `CREATE TRIGGER refuse_batch_outbox BEFORE INSERT ON outbox WHEN NEW.kind = 'signal.event' BEGIN SELECT RAISE(FAIL, 'refused'); END`)
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.Error(t, err)
	var batches, members, events int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batches`).Scan(&batches))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batch_events`).Scan(&members))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_events`).Scan(&events))
	require.Zero(t, batches)
	require.Zero(t, members)
	require.Zero(t, events)
}

func TestSignalPolicyRetentionPrunesCooldownAndClosedBatches(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	now := start
	store := policyStore(t, &now)
	_, err := store.SaveSignalRule(ctx, signal.Rule{Name: "cooldown", Types: []signal.Type{signal.UpdateSucceeded}, MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyImmediate, CooldownSeconds: 3600})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	var cooldowns, kept int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_cooldowns`).Scan(&cooldowns))
	require.Equal(t, 1, cooldowns)
	now = start.Add(90 * 24 * time.Hour)
	require.NoError(t, store.PruneWebhookAttempts(ctx))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_cooldowns`).Scan(&kept))
	require.Equal(t, 1, kept, "the exact 90-day boundary is retained")
	now = now.Add(time.Nanosecond)
	require.NoError(t, store.PruneWebhookAttempts(ctx))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_cooldowns`).Scan(&kept))
	require.Zero(t, kept)

	// A closed aggregate batch and its members age out on the same boundary.
	now = start
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "group", Types: []signal.Type{signal.FeedRestored}, MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyAggregate, GroupWindowSeconds: 60})
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.FeedRestored, "one")
	require.NoError(t, err)
	now = start.Add(61 * time.Second)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	var batches int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batches WHERE flushed_at <> ''`).Scan(&batches))
	require.Equal(t, 1, batches)
	now = start.Add(61*time.Second + 90*24*time.Hour)
	require.NoError(t, store.PruneWebhookAttempts(ctx))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batches WHERE flushed_at <> ''`).Scan(&kept))
	require.Equal(t, 1, kept, "the exact boundary is retained")
	now = now.Add(time.Nanosecond)
	require.NoError(t, store.PruneWebhookAttempts(ctx))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_batches WHERE flushed_at <> ''`).Scan(&kept))
	require.Zero(t, kept)
}

func TestExistingDefaultRulesKeepWorking(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	rule, err := store.SaveSignalRule(ctx, signal.Rule{Name: "default", Types: []signal.Type{signal.UpdateFailed}, MinSeverity: signal.Warning, Enabled: true})
	require.NoError(t, err)
	require.Equal(t, signal.PolicyImmediate, rule.Policy)
	require.Zero(t, rule.CooldownSeconds)
	require.Empty(t, rule.Reason)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	for i := 0; i < 5; i++ {
		_, err := store.EmitSignal(ctx, signal.UpdateFailed, "one")
		require.NoError(t, err)
	}
	require.Equal(t, 1, targetCount(t, store), "existing incident one-alert behavior is unchanged")
	settings, err := store.SignalSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, signal.DefaultSettings(), settings)
}
