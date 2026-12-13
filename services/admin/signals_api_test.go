package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/signal"
	"github.com/stretchr/testify/require"
)

func TestSignalRulesAPIRejectsExpressionsAndUnknownTypes(t *testing.T) {
	store, _, err := mgmtstore.Open(context.Background(), filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	srv := &Server{opts: Options{Signals: store}}
	for _, body := range []string{
		`{"name":"x","types":["update_failed"],"min_severity":"warning","enabled":true,"expression":"feed == x"}`,
		`{"name":"x","types":["arbitrary"],"min_severity":"warning","enabled":true}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/signals/rules", strings.NewReader(body))
		rec := httptest.NewRecorder()
		srv.handleSaveSignalRule(rec, req)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	}
	rules, err := store.ListSignalRules(context.Background())
	require.NoError(t, err)
	require.Empty(t, rules)
}

func TestIncidentAPIRequiresConfirmationAndUpdatesSetting(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.EmitSignal(ctx, signal.UpdateFailed, "one")
	require.NoError(t, err)
	incidents, err := store.ListIncidents(ctx, 10)
	require.NoError(t, err)
	require.Len(t, incidents, 1)
	srv := &Server{opts: Options{Signals: store}}

	for _, body := range []string{`{}`, `{"confirmed":false}`, `{"confirmed":true,"unexpected":1}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/signals/incidents/1/close", strings.NewReader(body))
		req.SetPathValue("id", strconv.FormatInt(incidents[0].ID, 10))
		rec := httptest.NewRecorder()
		srv.handleCloseIncident(rec, req)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	}
	incidents, err = store.ListIncidents(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, incidents[0].ClosedAt)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/signals/incidents/1/close", strings.NewReader(`{"confirmed":true}`))
	req.SetPathValue("id", strconv.FormatInt(incidents[0].ID, 10))
	rec := httptest.NewRecorder()
	srv.handleCloseIncident(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"close_reason":"manual"`)

	for _, test := range []struct {
		body string
		want int
	}{
		{`{"incident_window_seconds":0}`, http.StatusUnprocessableEntity},
		{`{"incident_window_seconds":10}`, http.StatusNoContent},
	} {
		req = httptest.NewRequest(http.MethodPut, "/api/v1/signals/incidents/settings", strings.NewReader(test.body))
		rec = httptest.NewRecorder()
		srv.handleIncidentSettings(rec, req)
		require.Equal(t, test.want, rec.Code)
	}
	window, err := store.IncidentWindowSeconds(ctx)
	require.NoError(t, err)
	require.Equal(t, 10, window)
}
