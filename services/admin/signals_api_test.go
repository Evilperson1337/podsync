package admin

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestIncidentAPIPageReachesOldOpenIncident(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	for i := 0; i < 101; i++ {
		_, err := store.EmitSignal(ctx, signal.UpdateFailed, fmt.Sprintf("feed-%03d", i))
		require.NoError(t, err)
	}
	srv := &Server{opts: Options{Signals: store}}
	for _, path := range []string{
		"/api/v1/signals/incidents?before_id=1",
		"/api/v1/signals/incidents?before_id=-1&before_closed=0",
		"/api/v1/signals/incidents?before_id=1&before_closed=no",
	} {
		rec := httptest.NewRecorder()
		srv.handleIncidentPage(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	}
	first := httptest.NewRecorder()
	srv.handleSignals(first, httptest.NewRequest(http.MethodGet, "/api/v1/signals", nil))
	require.Equal(t, http.StatusOK, first.Code)
	var firstPage struct {
		Incidents []signal.Incident `json:"incidents"`
		More      bool              `json:"incidents_has_more"`
	}
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &firstPage))
	require.Len(t, firstPage.Incidents, 100)
	require.True(t, firstPage.More)
	last := firstPage.Incidents[len(firstPage.Incidents)-1]
	path := fmt.Sprintf("/api/v1/signals/incidents?before_id=%d&before_closed=0", last.ID)
	second := httptest.NewRecorder()
	srv.handleIncidentPage(second, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, second.Code)
	var secondPage struct {
		Incidents []signal.Incident `json:"incidents"`
		More      bool              `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(second.Body.Bytes(), &secondPage))
	require.Len(t, secondPage.Incidents, 1)
	require.False(t, secondPage.More)
	require.Equal(t, "feed-000", secondPage.Incidents[0].FeedID)
	closePath := fmt.Sprintf("/api/v1/signals/incidents/%d/close", secondPage.Incidents[0].ID)
	closeReq := httptest.NewRequest(http.MethodPost, closePath, strings.NewReader(`{"confirmed":true}`))
	closeReq.SetPathValue("id", strconv.FormatInt(secondPage.Incidents[0].ID, 10))
	closed := httptest.NewRecorder()
	srv.handleCloseIncident(closed, closeReq)
	require.Equal(t, http.StatusOK, closed.Code)
}
