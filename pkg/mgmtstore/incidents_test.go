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

func TestIncidentGroupingAndResolution(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store, _, err := openWith(ctx, filepath.Join(t.TempDir(), "management.db"), func() time.Time { return now })
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	window, err := store.IncidentWindowSeconds(ctx)
	require.NoError(t, err)
	require.Equal(t, 3600, window)

	for i := 0; i < 5; i++ {
		_, err := store.EmitSignal(ctx, signal.UpdateFailed, "one")
		require.NoError(t, err)
		now = now.Add(10 * time.Minute)
	}
	incidents, err := store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 1)
	require.Equal(t, 5, incidents[0].EventCount)
	require.Empty(t, incidents[0].ClosedAt)
	var memberships int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_incident_events WHERE incident_id = ?`, incidents[0].ID).Scan(&memberships))
	require.Equal(t, 5, memberships)

	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "two")
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.FeedRetired, "one")
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.StorageNearlyFull, "")
	require.NoError(t, err)
	incidents, err = store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 4, "feed, type, and global events have separate incidents")

	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	incidents, err = store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 4, "success must not create an incident")
	for _, incident := range incidents {
		if incident.FeedID == "one" && incident.Type == signal.UpdateFailed {
			require.NotEmpty(t, incident.ClosedAt)
			require.Equal(t, "success", incident.CloseReason)
		} else {
			require.Empty(t, incident.ClosedAt)
		}
	}
	_, err = store.EmitSignal(ctx, signal.FeedRestored, "one")
	require.NoError(t, err)
	incidents, err = store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 4, "informational restoration does not open an incident")
}

func TestIncidentWindowBoundaryManualCloseAndOldResolution(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store, _, err := openWith(ctx, filepath.Join(t.TempDir(), "management.db"), func() time.Time { return now })
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	require.NoError(t, store.SetIncidentWindowSeconds(ctx, 10))
	require.Error(t, store.SetIncidentWindowSeconds(ctx, 0))
	require.Error(t, store.SetIncidentWindowSeconds(ctx, 604801))

	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	now = now.Add(10 * time.Second)
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	incidents, err := store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 1, "the exact window boundary belongs to the current incident")
	require.Equal(t, 2, incidents[0].EventCount)

	now = now.Add(10*time.Second + time.Nanosecond)
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	incidents, err = store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 2)
	newest := incidents[0]
	closed, err := store.CloseIncident(ctx, newest.ID)
	require.NoError(t, err)
	require.Equal(t, "manual", closed.CloseReason)
	require.NoError(t, store.SetIncidentWindowSeconds(ctx, 3600))
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	incidents, err = store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 3, "manual closure never reopens the incident")
	require.Equal(t, 1, incidents[0].EventCount)
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	incidents, err = store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Equal(t, "success", incidents[0].CloseReason)
	require.Equal(t, "manual", incidents[1].CloseReason)
	require.Equal(t, "success", incidents[2].CloseReason, "success closes older open incidents outside the window")
}

func TestIncidentMembershipRollsBackWithEvent(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	_, err = store.db().ExecContext(ctx, `CREATE TRIGGER refuse_incident_outbox BEFORE INSERT ON outbox WHEN NEW.kind = 'signal.event' BEGIN SELECT RAISE(FAIL, 'refused'); END`)
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.Error(t, err)
	incidents, err := store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 1)
	require.Equal(t, 1, incidents[0].EventCount)
	var memberships int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_incident_events`).Scan(&memberships))
	require.Equal(t, 1, memberships)
}

func TestConcurrentIncidentsSurviveRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "management.db")
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store, _, err := openWith(ctx, path, func() time.Time { return clock })
	require.NoError(t, err)
	var wg sync.WaitGroup
	errors := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.EmitSignal(ctx, signal.UpdateFailed, "one")
			errors <- err
		}()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
	require.NoError(t, store.Close())
	store, _, err = Open(ctx, path)
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	incidents, err := store.ListIncidents(ctx, 100)
	require.NoError(t, err)
	require.Len(t, incidents, 1)
	require.Equal(t, 16, incidents[0].EventCount)
}

func TestIncidentSendsOneAlertAndSuccessResetsIt(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "updates", Types: []signal.Type{signal.UpdateFailed, signal.UpdateSucceeded}, MinSeverity: signal.Info, Enabled: true})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "ops", URLRef: "env:WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	for i := 0; i < 5; i++ {
		_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
		require.NoError(t, err)
	}
	var targets int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_event_targets`).Scan(&targets))
	require.Equal(t, 1, targets, "five failures in one incident send one alert")
	_, err = store.EmitSignal(ctx, signal.UpdateSucceeded, "one")
	require.NoError(t, err)
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_event_targets`).Scan(&targets))
	require.Equal(t, 3, targets, "success and the next failure each send")
}

func TestIncidentAlertsWhenRuleAppearsAfterFirstFailure(t *testing.T) {
	ctx := context.Background()
	store, _, err := Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	_, err = store.SaveSignalRule(ctx, signal.Rule{Name: "updates", Types: []signal.Type{signal.UpdateFailed}, MinSeverity: signal.Warning, Enabled: true})
	require.NoError(t, err)
	_, err = store.SaveWebhookDestination(ctx, WebhookDestination{Name: "ops", URLRef: "env:WEBHOOK_URL", Enabled: true})
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
		require.NoError(t, err)
	}
	var targets int
	require.NoError(t, store.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_event_targets`).Scan(&targets))
	require.Equal(t, 1, targets, "the first target-bearing event alerts once")
	incidents, err := store.ListIncidents(ctx, 10)
	require.NoError(t, err)
	require.Len(t, incidents, 1)
	require.Equal(t, 3, incidents[0].EventCount)
}
