package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/services/update"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRetirement struct {
	state     mgmtstore.FeedLifecycle
	calls     int
	partial   bool
	uncertain bool
}

func (f *fakeRetirement) FeedLifecycles(context.Context) ([]mgmtstore.FeedLifecycle, error) {
	return []mgmtstore.FeedLifecycle{f.state}, nil
}

func (f *fakeRetirement) FeedLifecycle(_ context.Context, id string) (mgmtstore.FeedLifecycle, error) {
	if id != f.state.ID {
		return mgmtstore.FeedLifecycle{}, mgmtstore.ErrRevisionConflict
	}
	return f.state, nil
}

func (f *fakeRetirement) ApplyFeedAction(_ context.Context, _ string, expected int64, action mgmtstore.FeedAction) (mgmtstore.FeedLifecycle, error) {
	f.calls++
	if expected != f.state.Revision {
		return mgmtstore.FeedLifecycle{}, mgmtstore.ErrRevisionConflict
	}
	if err := mgmtstore.CheckFeedAction(f.state, action); err != nil {
		return mgmtstore.FeedLifecycle{}, err
	}
	if f.uncertain {
		return mgmtstore.FeedLifecycle{}, update.ErrRetirementUncertain
	}
	now := "2026-01-01T00:00:00Z"
	switch action {
	case mgmtstore.ActionPause:
		f.state.PausedAt = now
	case mgmtstore.ActionResume:
		f.state.PausedAt, f.state.ArchivedAt = "", ""
	case mgmtstore.ActionArchive:
		f.state.ArchivedAt = now
	case mgmtstore.ActionUnpublish:
		f.state.UnpublishedAt = now
		preference := true
		f.state.SavedOPML = &preference
	case mgmtstore.ActionRepublish:
		f.state.UnpublishedAt = ""
	case mgmtstore.ActionRetire:
		f.state.RetiredAt = now
	case mgmtstore.ActionRestore:
		f.state.RetiredAt = ""
		f.state.PausedAt = now
		f.state.UnpublishedAt = now
		preference := true
		f.state.SavedOPML = &preference
	}
	f.state.Revision++
	if f.partial {
		return f.state, ErrRetirementSchedule
	}
	return f.state, nil
}

func TestRetirementReportsUncertainOutcome(t *testing.T) {
	retirement := &fakeRetirement{state: mgmtstore.FeedLifecycle{ID: "one", Revision: 1}, uncertain: true}
	srv, signIn := fullServerWith(t, nil, func(opts *Options, _ *mgmtstore.Store) { opts.Retirement = retirement })
	admin := signIn(authz.RoleAdministrator)
	planRec := serve(srv, requestFor("GET /api/v1/retirement", admin))
	var body struct {
		Feeds []retirementPlan `json:"feeds"`
	}
	require.NoError(t, json.Unmarshal(planRec.Body.Bytes(), &body))
	result := sendJSON(t, srv, "POST /api/v1/feeds/one/retire", admin, map[string]any{"token": body.Feeds[0].Token, "confirmed": true})
	require.Equal(t, http.StatusServiceUnavailable, result.Code, result.Body.String())
	require.Contains(t, result.Body.String(), "could not be confirmed")
}

func TestRetirementRequiresPlanAndReportsPartialSchedule(t *testing.T) {
	retirement := &fakeRetirement{state: mgmtstore.FeedLifecycle{ID: "one", Revision: 1}, partial: true}
	srv, signIn := fullServerWith(t, nil, func(opts *Options, _ *mgmtstore.Store) { opts.Retirement = retirement })
	admin := signIn(authz.RoleAdministrator)
	listener := signIn(authz.RoleListener)
	planRec := serve(srv, requestFor("GET /api/v1/retirement", admin))
	require.Equal(t, http.StatusOK, planRec.Code, planRec.Body.String())
	var body struct {
		Feeds []retirementPlan `json:"feeds"`
	}
	require.NoError(t, json.Unmarshal(planRec.Body.Bytes(), &body))
	require.Len(t, body.Feeds, 1)
	require.Equal(t, "retire", body.Feeds[0].Action)
	token := body.Feeds[0].Token
	assertPlainRefusals(t, srv, "POST /api/v1/feeds/one/retire", admin, token, func() int { return retirement.calls })
	denied := sendJSON(t, srv, "POST /api/v1/feeds/one/retire", listener, map[string]any{"token": token, "confirmed": true})
	require.Equal(t, http.StatusForbidden, denied.Code)
	require.Zero(t, retirement.calls)

	result := sendJSON(t, srv, "POST /api/v1/feeds/one/retire", admin, map[string]any{"token": token, "confirmed": true})
	require.Equal(t, http.StatusAccepted, result.Code, result.Body.String())
	require.Contains(t, result.Body.String(), `"runtime_warning"`)
	require.Contains(t, result.Body.String(), `"retired_at"`)
	require.Equal(t, 1, retirement.calls)

	stale := sendJSON(t, srv, "POST /api/v1/feeds/one/retire", admin, map[string]any{"token": token, "confirmed": true})
	require.Equal(t, http.StatusConflict, stale.Code)
	require.Equal(t, 1, retirement.calls)
}

func TestLifecycleActionsArePlannedSealedConfirmedAndAudited(t *testing.T) {
	ctx := context.Background()
	var storeRef *mgmtstore.Store
	srv, signIn := fullServerWith(t, nil, func(opts *Options, store *mgmtstore.Store) {
		storeRef = store
		require.NoError(t, store.Import(ctx, "config.toml", []mgmtstore.ImportedFeed{{
			ID: "one", Settings: "url = \"https://example.com/one\"\nopml = true",
		}}, ""))
		opts.Retirement = store
	})
	admin := signIn(authz.RoleAdministrator)
	listener := signIn(authz.RoleListener)
	readPlan := func() retirementPlan {
		t.Helper()
		rec := serve(srv, requestFor("GET /api/v1/retirement", admin))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body struct {
			Feeds []retirementPlan `json:"feeds"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Len(t, body.Feeds, 1)
		return body.Feeds[0]
	}
	tokenFor := func(plan retirementPlan, action mgmtstore.FeedAction) string {
		t.Helper()
		for _, item := range plan.Actions {
			if item.Action == action {
				return item.Token
			}
		}
		t.Fatalf("plan has no action %s: %+v", action, plan.Actions)
		return ""
	}
	post := func(route, token string, cookie *http.Cookie) *httptest.ResponseRecorder {
		return sendJSON(t, srv, "POST "+route, cookie, map[string]any{"token": token, "confirmed": true})
	}
	decodeState := func(rec *httptest.ResponseRecorder) mgmtstore.FeedLifecycle {
		t.Helper()
		var state mgmtstore.FeedLifecycle
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &state))
		return state
	}

	plan := readPlan()
	require.Equal(t, "retire", plan.Action)
	require.Len(t, plan.Actions, 4, "pause, archive, unpublish and retire are available for an active feed")
	for _, action := range []mgmtstore.FeedAction{mgmtstore.ActionPause, mgmtstore.ActionArchive, mgmtstore.ActionUnpublish, mgmtstore.ActionRetire} {
		require.NotEmpty(t, tokenFor(plan, action))
	}
	unpublishToken := tokenFor(plan, mgmtstore.ActionUnpublish)
	assertPlainRefusals(t, srv, "POST /api/v1/feeds/one/unpublish", admin, unpublishToken, func() int {
		state, err := storeRef.FeedLifecycle(ctx, "one")
		require.NoError(t, err)
		return int(state.Revision - 1)
	})
	denied := post("/api/v1/feeds/one/unpublish", unpublishToken, listener)
	require.Equal(t, http.StatusForbidden, denied.Code)

	rec := post("/api/v1/feeds/one/unpublish", unpublishToken, admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	state := decodeState(rec)
	assert.True(t, state.Unpublished())
	require.NotNil(t, state.SavedOPML)
	assert.True(t, *state.SavedOPML)

	plan = readPlan()
	require.Contains(t, plan.Action, "retire")
	require.NotEmpty(t, tokenFor(plan, mgmtstore.ActionRepublish))
	rec = post("/api/v1/feeds/one/republish", tokenFor(plan, mgmtstore.ActionRepublish), admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	state = decodeState(rec)
	assert.False(t, state.Unpublished())

	plan = readPlan()
	rec = post("/api/v1/feeds/one/pause", tokenFor(plan, mgmtstore.ActionPause), admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	state = decodeState(rec)
	assert.True(t, state.Paused())

	plan = readPlan()
	rec = post("/api/v1/feeds/one/archive", tokenFor(plan, mgmtstore.ActionArchive), admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	state = decodeState(rec)
	assert.True(t, state.Archived())

	plan = readPlan()
	rec = post("/api/v1/feeds/one/resume", tokenFor(plan, mgmtstore.ActionResume), admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	state = decodeState(rec)
	assert.False(t, state.Paused())
	assert.False(t, state.Archived())

	plan = readPlan()
	rec = post("/api/v1/feeds/one/retire", tokenFor(plan, mgmtstore.ActionRetire), admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	state = decodeState(rec)
	assert.True(t, state.Retired())

	plan = readPlan()
	rec = post("/api/v1/feeds/one/restore", tokenFor(plan, mgmtstore.ActionRestore), admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	state = decodeState(rec)
	assert.False(t, state.Retired())
	assert.True(t, state.Paused())
	assert.True(t, state.Unpublished())
	require.NotNil(t, state.SavedOPML)
	assert.True(t, *state.SavedOPML)

	events, err := storeRef.ListSignals(ctx, 20)
	require.NoError(t, err)
	types := map[string]bool{}
	for _, event := range events {
		types[string(event.Type)] = true
	}
	for _, kind := range []string{"feed_unpublished", "feed_republished", "feed_paused", "feed_archived", "feed_resumed", "feed_retired", "feed_restored"} {
		assert.True(t, types[kind], "missing audit event %s", kind)
	}
}
