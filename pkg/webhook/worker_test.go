package webhook

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/netpolicy"
	"github.com/mxpv/podsync/pkg/restoregate"
	"github.com/mxpv/podsync/pkg/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkerDeliversStableEventAndRecordsOnlySafeFacts(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "failures", Types: []signal.Type{signal.UpdateFailed}, MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	var received signal.Event
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&received))
		require.Equal(t, received.ID, r.Header.Get("X-Podsync-Event-ID"))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	t.Setenv("PODSYNC_TEST_WEBHOOK_URL", server.URL+"/hook?secret=must-not-appear")
	_, err = store.SaveWebhookDestination(ctx, mgmtstore.WebhookDestination{Name: "receiver", URLRef: "env:PODSYNC_TEST_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	event, err := store.EmitSignal(ctx, signal.UpdateFailed, "feed")
	require.NoError(t, err)
	client, err := netpolicy.NewProbeClient(server.URL, netpolicy.Config{PrivateCIDRs: []string{"127.0.0.1/32"}})
	require.NoError(t, err)
	require.NoError(t, (Worker{Store: store, Sender: client}).RunOnce(ctx))
	require.Equal(t, event.ID, received.ID)
	deliveries, err := store.ListWebhookDeliveries(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, "delivered", deliveries[0].Status)
	attempts, err := store.ListWebhookAttempts(ctx, deliveries[0].ID)
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, attempts[0].HTTPStatus)
	encoded, err := json.Marshal(struct {
		Deliveries any
		Attempts   any
	}{deliveries, attempts})
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "must-not-appear")
}

func TestWorkerRecordsPrivateDestinationRefusal(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "failures", Types: []signal.Type{signal.UpdateFailed}, MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("private receiver must not be reached") }))
	defer server.Close()
	t.Setenv("PODSYNC_TEST_PRIVATE_WEBHOOK", server.URL)
	_, err = store.SaveWebhookDestination(ctx, mgmtstore.WebhookDestination{Name: "private", URLRef: "env:PODSYNC_TEST_PRIVATE_WEBHOOK", Enabled: true})
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "feed")
	require.NoError(t, err)
	client, err := netpolicy.NewProbeClient(server.URL, netpolicy.Config{})
	require.NoError(t, err)
	require.NoError(t, (Worker{Store: store, Sender: client}).RunOnce(ctx))
	deliveries, err := store.ListWebhookDeliveries(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, "destination_denied", deliveries[0].LastErrorCode)
	attempts, err := store.ListWebhookAttempts(ctx, deliveries[0].ID)
	require.NoError(t, err)
	require.Equal(t, "destination_denied", attempts[0].ErrorCode)
}

func TestWorkerDeliversAggregatePayloadWithCountAndDetails(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "group", Types: []signal.Type{signal.UpdateSucceeded}, MinSeverity: signal.Info, Enabled: true, Policy: signal.PolicyAggregate, GroupWindowSeconds: 1})
	require.NoError(t, err)
	var received signal.Event
	var receivedID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedID = r.Header.Get("X-Podsync-Event-ID")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&received))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("PODSYNC_TEST_AGGREGATE_WEBHOOK", server.URL)
	_, err = store.SaveWebhookDestination(ctx, mgmtstore.WebhookDestination{Name: "receiver", URLRef: "env:PODSYNC_TEST_AGGREGATE_WEBHOOK", Enabled: true})
	require.NoError(t, err)
	first, err := store.EmitSignal(ctx, signal.UpdateSucceeded, "feed")
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "feed")
	require.NoError(t, err)
	time.Sleep(1200 * time.Millisecond)
	client, err := netpolicy.NewProbeClient(server.URL, netpolicy.Config{PrivateCIDRs: []string{"127.0.0.1/32"}})
	require.NoError(t, err)
	require.NoError(t, (Worker{Store: store, Sender: client}).RunOnce(ctx))
	require.Equal(t, first.ID, received.ID)
	require.Equal(t, first.ID, receivedID)
	require.Equal(t, "aggregate", received.DeliveryPolicy)
	require.Equal(t, 2, received.EventCount)
	require.Len(t, received.Events, 2)
}

func TestEveryCatalogueTypeCanReachWebhook(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	kinds := make([]signal.Type, 0, len(signal.Catalogue()))
	for _, item := range signal.Catalogue() {
		kinds = append(kinds, item.Type)
	}
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "all", Types: kinds, MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	received := make(map[signal.Type]string)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event signal.Event
		require.NoError(t, json.NewDecoder(r.Body).Decode(&event))
		require.Equal(t, event.ID, r.Header.Get("X-Podsync-Event-ID"))
		received[event.Type] = event.ID
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("PODSYNC_TEST_ALL_WEBHOOKS", server.URL)
	_, err = store.SaveWebhookDestination(ctx, mgmtstore.WebhookDestination{Name: "all", URLRef: "env:PODSYNC_TEST_ALL_WEBHOOKS", Enabled: true})
	require.NoError(t, err)
	for _, item := range signal.Catalogue() {
		feedID := ""
		if item.FeedScoped {
			feedID = "feed"
		}
		_, err := store.EmitSignal(ctx, item.Type, feedID)
		require.NoError(t, err)
	}
	client, err := netpolicy.NewProbeClient(server.URL, netpolicy.Config{PrivateCIDRs: []string{"127.0.0.1/32"}})
	require.NoError(t, err)
	require.NoError(t, (Worker{Store: store, Sender: client}).RunOnce(ctx))
	require.Len(t, received, len(kinds))
	for _, kind := range kinds {
		require.NotEmpty(t, received[kind])
	}
}

func TestWorkerPausesDeliveriesDuringRestore(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "failures", Types: []signal.Type{signal.UpdateFailed}, MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	var received atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("PODSYNC_TEST_GATED_WEBHOOK_URL", server.URL)
	_, err = store.SaveWebhookDestination(ctx, mgmtstore.WebhookDestination{Name: "receiver", URLRef: "env:PODSYNC_TEST_GATED_WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "feed")
	require.NoError(t, err)
	client, err := netpolicy.NewProbeClient(server.URL, netpolicy.Config{PrivateCIDRs: []string{"127.0.0.1/32"}})
	require.NoError(t, err)

	require.NoError(t, store.PrepareWebhookDeliveries(ctx))
	gate := restoregate.New()
	worker := Worker{Store: store, Sender: client, Gate: gate}
	gate.Enter()
	require.NoError(t, worker.RunOnce(ctx))
	assert.Zero(t, received.Load(), "no webhook request starts while the restore gate is held")
	deliveries, err := store.ListWebhookDeliveries(ctx, 10)
	require.NoError(t, err)
	require.Len(t, deliveries, 1)
	assert.Equal(t, "pending", deliveries[0].Status)
	assert.Zero(t, deliveries[0].Attempts, "no attempt is claimed during the restore")
	attempts, err := store.ListWebhookAttempts(ctx, deliveries[0].ID)
	require.NoError(t, err)
	assert.Empty(t, attempts)

	gate.Leave()
	require.NoError(t, worker.RunOnce(ctx))
	assert.Equal(t, int32(1), received.Load(), "queued deliveries resume after the restore gate releases")
	deliveries, err = store.ListWebhookDeliveries(ctx, 10)
	require.NoError(t, err)
	assert.Equal(t, "delivered", deliveries[0].Status)
}
