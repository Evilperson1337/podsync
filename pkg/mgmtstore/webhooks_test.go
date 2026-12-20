package mgmtstore

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/signal"
	"github.com/stretchr/testify/require"
)

func webhookStore(t *testing.T) (*Store, *time.Time, string) {
	t.Helper()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "management.db")
	store, _, err := openWith(context.Background(), path, func() time.Time { return now })
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store, &now, path
}

func queuedSignal(t *testing.T, store *Store) signal.Event {
	t.Helper()
	ctx := context.Background()
	_, err := store.SaveSignalRule(ctx, signal.Rule{Name: "failure", Types: []signal.Type{signal.UpdateFailed}, MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "sink", URLRef: "env:TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	event, err := store.EmitSignal(ctx, signal.UpdateFailed, "feed")
	require.NoError(t, err)
	return event
}

func TestWebhookOutboxPreparationFreezesDestinations(t *testing.T) {
	ctx := context.Background()
	store, _, _ := webhookStore(t)
	event := queuedSignal(t, store)
	_, err := store.SaveWebhookDestination(ctx, WebhookDestination{ID: 1, Name: "changed", URLRef: "env:OTHER_URL", Enabled: true})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "new", URLRef: "env:NEW_URL", Enabled: true})
	require.NoError(t, err)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	delivery, _, ok, err := store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, delivery.Event.ID)
	require.Equal(t, "env:TEST_WEBHOOK_URL", delivery.URLRef)
	var count int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_deliveries`).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE kind = 'signal.event' AND status = 'pending'`).Scan(&count))
	require.Zero(t, count)
}

func TestWebhookRetryBackoffCapAndRestart(t *testing.T) {
	ctx := context.Background()
	store, now, path := webhookStore(t)
	event := queuedSignal(t, store)
	require.NoError(t, store.SetWebhookMaxAttempts(ctx, 2))
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	first, attempt, ok, err := store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, first.Event.ID)
	require.NoError(t, store.FinishWebhookAttempt(ctx, attempt, false, 503, "http_error"))
	_, _, ok, err = store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.False(t, ok)
	require.NoError(t, store.Close())
	*now = now.Add(time.Minute)
	reopened, _, err := openWith(ctx, path, func() time.Time { return *now })
	require.NoError(t, err)
	defer func() { _ = reopened.Close() }()
	second, retry, ok, err := reopened.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, second.Event.ID)
	require.Equal(t, 2, retry.Number)
	require.NoError(t, reopened.FinishWebhookAttempt(ctx, retry, false, 500, "http_error"))
	*now = now.Add(10 * time.Minute)
	_, _, ok, err = reopened.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.False(t, ok)
	deliveries, err := reopened.ListWebhookDeliveries(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, "exhausted", deliveries[0].Status)
	attempts, err := reopened.ListWebhookAttempts(ctx, deliveries[0].ID)
	require.NoError(t, err)
	require.Len(t, attempts, 2)
}

func TestWebhookCrashAfterAcceptanceRetriesUnknownOutcome(t *testing.T) {
	ctx := context.Background()
	store, now, path := webhookStore(t)
	event := queuedSignal(t, store)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	_, first, ok, err := store.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	// Simulate a receiver accepting POST, then a process crash before the success write.
	require.NoError(t, store.Close())
	*now = now.Add(61 * time.Second)
	reopened, _, err := openWith(ctx, path, func() time.Time { return *now })
	require.NoError(t, err)
	defer func() { _ = reopened.Close() }()
	delivery, second, ok, err := reopened.ClaimDueWebhook(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, delivery.Event.ID)
	require.Equal(t, 2, second.Number)
	require.Error(t, reopened.FinishWebhookAttempt(ctx, first, true, 200, ""), "late old completion cannot overwrite retry")
	require.NoError(t, reopened.FinishWebhookAttempt(ctx, second, true, 200, ""))
	attempts, err := reopened.ListWebhookAttempts(ctx, delivery.ID)
	require.NoError(t, err)
	require.Equal(t, "outcome_unknown", attempts[0].ErrorCode)
	require.Empty(t, attempts[1].ErrorCode)
}

func TestWebhookClaimIsExclusiveAndRetentionHasExactBoundary(t *testing.T) {
	ctx := context.Background()
	store, now, _ := webhookStore(t)
	queuedSignal(t, store)
	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	var wg sync.WaitGroup
	claims := make(chan bool, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _, ok, err := store.ClaimDueWebhook(ctx); claims <- err == nil && ok }()
	}
	wg.Wait()
	close(claims)
	count := 0
	for ok := range claims {
		if ok {
			count++
		}
	}
	require.Equal(t, 1, count)
	*now = now.Add(90 * 24 * time.Hour)
	require.NoError(t, store.PruneWebhookAttempts(ctx))
	var kept int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_delivery_attempts`).Scan(&kept))
	require.Equal(t, 1, kept)
	*now = now.Add(time.Nanosecond)
	require.NoError(t, store.PruneWebhookAttempts(ctx))
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_delivery_attempts`).Scan(&kept))
	require.Zero(t, kept)
}
