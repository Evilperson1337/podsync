package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/services/update"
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

func (f *fakeRetirement) SetFeedRetired(_ context.Context, _ string, expected int64, retire bool) (mgmtstore.FeedLifecycle, error) {
	f.calls++
	if expected != f.state.Revision {
		return mgmtstore.FeedLifecycle{}, mgmtstore.ErrRevisionConflict
	}
	if f.uncertain {
		return mgmtstore.FeedLifecycle{}, update.ErrRetirementUncertain
	}
	f.state.Revision++
	if retire {
		f.state.RetiredAt = "2026-01-01T00:00:00Z"
	} else {
		f.state.RetiredAt = ""
	}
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
