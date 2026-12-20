package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/recovery"
	"github.com/mxpv/podsync/pkg/safeguard"
	"github.com/mxpv/podsync/services/update"
)

// fakeDeletion serves one feed's plan; DeleteFeed runs only what accept approves.
type fakeDeletion struct {
	plan    FeedDeletionPlan
	planErr error
	runErr  error
	runs    int
}

func (f *fakeDeletion) DeletionPlan(_ context.Context, id string) (FeedDeletionPlan, error) {
	if f.planErr != nil {
		return FeedDeletionPlan{}, f.planErr
	}
	if id != f.plan.Feed.ID {
		return FeedDeletionPlan{}, sql.ErrNoRows
	}
	return f.plan, nil
}

func (f *fakeDeletion) DeleteFeed(ctx context.Context, id string, accept func(FeedDeletionPlan) error) (FeedDeletionResult, error) {
	plan, err := f.DeletionPlan(ctx, id)
	if err != nil {
		return FeedDeletionResult{}, err
	}
	if err := accept(plan); err != nil {
		return FeedDeletionResult{}, err
	}
	if len(plan.Blockers) > 0 {
		return FeedDeletionResult{}, &DeletionBlockedError{Blockers: plan.Blockers}
	}
	f.runs++
	if f.runErr != nil {
		return FeedDeletionResult{}, f.runErr
	}
	return FeedDeletionResult{FeedID: id, BackupID: "backup-1.age", Files: len(plan.Files), Bytes: plan.Bytes, Episodes: plan.Episodes}, nil
}

func retiredFeedPlan(id string) FeedDeletionPlan {
	return FeedDeletionPlan{
		Feed:     mgmtstore.FeedLifecycle{ID: id, Revision: 2, RetiredAt: "2026-12-01T00:00:00Z"},
		Backup:   &recovery.Backup{ID: "backup-1.age", CreatedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)},
		Files:    []update.FeedFile{{Name: id + ".xml", Size: 10}, {Name: id + "/e1.mp3", Size: 100}},
		Bytes:    110,
		Episodes: 1,
		Records:  mgmtstore.FeedRecords{Counts: []mgmtstore.FeedRecordCount{{Kind: "signal rules", Count: 1}}, SignalRules: []mgmtstore.FeedSignalRule{{ID: 3, Name: "pager"}}},
	}
}

func deletionServer(t *testing.T, deletion *fakeDeletion) (*Server, func(authz.Role) *http.Cookie) {
	t.Helper()
	return fullServerWith(t, nil, func(opts *Options, _ *mgmtstore.Store) { opts.Deletion = deletion })
}

func readDeletionPlan(t *testing.T, srv *Server, admin *http.Cookie, id string) deletionPlan {
	t.Helper()
	rec := serve(srv, requestFor("GET /api/v1/feeds/"+id+"/deletion-plan", admin))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var plan deletionPlan
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &plan))
	return plan
}

func TestFeedDeletionRunsOnlyThroughItsPlanAndTheTypedFeedID(t *testing.T) {
	deletion := &fakeDeletion{plan: retiredFeedPlan("one")}
	srv, signIn := deletionServer(t, deletion)
	admin := signIn(authz.RoleAdministrator)

	plan := readDeletionPlan(t, srv, admin, "one")
	assert.Equal(t, "one", plan.Confirm, "the typed text is the feed ID")
	assert.Len(t, plan.Files, 2)
	assert.Equal(t, 1, plan.Episodes)
	assert.Equal(t, "pager", plan.Records.SignalRules[0].Name)
	assert.Equal(t, "backup-1.age", plan.Backup.ID)
	assert.NotEmpty(t, plan.Effects)

	route := "POST /api/v1/feeds/one/delete"
	assertTypedRefusals(t, srv, route, admin, plan.Seal, func() int { return deletion.runs })
	rec := sendJSON(t, srv, route, admin, safeguard.Request{Token: plan.Token, Confirm: "two"})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "another feed's ID is refused")
	assert.Zero(t, deletion.runs)

	rec = sendJSON(t, srv, route, admin, safeguard.Request{Token: plan.Token, Confirm: "one"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result FeedDeletionResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	assert.Equal(t, FeedDeletionResult{FeedID: "one", BackupID: "backup-1.age", Files: 2, Bytes: 110, Episodes: 1}, result)
	assert.Equal(t, 1, deletion.runs)
}

func TestFeedDeletionIsForAdministratorsOnly(t *testing.T) {
	deletion := &fakeDeletion{plan: retiredFeedPlan("one")}
	srv, signIn := deletionServer(t, deletion)
	plan := readDeletionPlan(t, srv, signIn(authz.RoleAdministrator), "one")
	listener := signIn(authz.RoleListener)

	rec := serve(srv, requestFor("GET /api/v1/feeds/one/deletion-plan", listener))
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = sendJSON(t, srv, "POST /api/v1/feeds/one/delete", listener, safeguard.Request{Token: plan.Token, Confirm: "one"})
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, apierror.KindForbidden, errorKind(t, rec))
	assert.Zero(t, deletion.runs, "a listener's confirmed request deletes nothing")
}

func TestFeedDeletionRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code int
	}{
		"not retired":    {mgmtstore.ErrFeedNotRetired, http.StatusConflict},
		"no vault":       {ErrDeletionNeedsVault, http.StatusUnprocessableEntity},
		"still updating": {ErrFeedUpdating, http.StatusConflict},
		"missing":        {sql.ErrNoRows, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			deletion := &fakeDeletion{planErr: tc.err}
			srv, signIn := deletionServer(t, deletion)
			admin := signIn(authz.RoleAdministrator)
			rec := serve(srv, requestFor("GET /api/v1/feeds/one/deletion-plan", admin))
			assert.Equal(t, tc.code, rec.Code, rec.Body.String())
			rec = sendJSON(t, srv, "POST /api/v1/feeds/one/delete", admin, safeguard.Request{Token: "t", Confirm: "one"})
			assert.Equal(t, tc.code, rec.Code, rec.Body.String())
			assert.Empty(t, srv.ops.List(authz.Principal{User: "someone-administrator", Role: authz.RoleAdministrator, Authenticated: true}), "a refusal leaves no operation")
		})
	}
}

// A plan that changed after it was shown (here a new file appeared) is stale, even with the right ID.
func TestFeedDeletionRefusesAChangedPlan(t *testing.T) {
	deletion := &fakeDeletion{plan: retiredFeedPlan("one")}
	srv, signIn := deletionServer(t, deletion)
	admin := signIn(authz.RoleAdministrator)
	plan := readDeletionPlan(t, srv, admin, "one")
	deletion.plan.Files = append(deletion.plan.Files, update.FeedFile{Name: "one/e2.mp3", Size: 5})
	rec := sendJSON(t, srv, "POST /api/v1/feeds/one/delete", admin, safeguard.Request{Token: plan.Token, Confirm: "one"})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Zero(t, deletion.runs)
}

func TestFeedDeletionPlanListsBlockersAndRefusesBlockedDeletion(t *testing.T) {
	plan := retiredFeedPlan("one")
	blocker := DeletionBlocker{
		Kind: "shared", Name: "one/shared.mp3",
		Message: "Object one/shared.mp3 is shared or has ambiguous ownership. Resolve the shared reference before deleting the feed.",
	}
	deletion := &fakeDeletion{plan: plan}
	deletion.plan.Blockers = []DeletionBlocker{blocker}
	deletion.plan.Findings = []archive.Finding{{Kind: archive.FindingShared, Name: "one/shared.mp3", FeedID: "one", Reason: blocker.Message}}
	srv, signIn := deletionServer(t, deletion)
	admin := signIn(authz.RoleAdministrator)

	read := readDeletionPlan(t, srv, admin, "one")
	require.Len(t, read.Blockers, 1)
	assert.Equal(t, "shared", read.Blockers[0].Kind)
	assert.Equal(t, "one/shared.mp3", read.Blockers[0].Name)
	assert.Contains(t, read.Blockers[0].Message, "shared reference")
	rec := sendJSON(t, srv, "POST /api/v1/feeds/one/delete", admin, safeguard.Request{Token: read.Token, Confirm: "one"})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "one/shared.mp3")
	assert.Contains(t, rec.Body.String(), "Resolve these first")
	assert.Zero(t, deletion.runs, "a blocked deletion never runs")
}

func TestFeedDeletionRefusesStalePlanWhenBlockerAppears(t *testing.T) {
	deletion := &fakeDeletion{plan: retiredFeedPlan("one")}
	srv, signIn := deletionServer(t, deletion)
	admin := signIn(authz.RoleAdministrator)
	plan := readDeletionPlan(t, srv, admin, "one")
	deletion.plan.Blockers = []DeletionBlocker{{Kind: "staged", Name: "one/e1.mp3.tmp-1", Message: "Temporary staged object one/e1.mp3.tmp-1 is an unfinished publish."}}
	rec := sendJSON(t, srv, "POST /api/v1/feeds/one/delete", admin, safeguard.Request{Token: plan.Token, Confirm: "one"})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "The plan changed since it was shown")
	assert.Zero(t, deletion.runs)
}

func TestFeedDeletionReportsAStopPartwayAsAFailedOperation(t *testing.T) {
	deletion := &fakeDeletion{plan: retiredFeedPlan("one"), runErr: ErrDeletionIncomplete}
	srv, signIn := deletionServer(t, deletion)
	admin := signIn(authz.RoleAdministrator)
	plan := readDeletionPlan(t, srv, admin, "one")
	rec := sendJSON(t, srv, "POST /api/v1/feeds/one/delete", admin, safeguard.Request{Token: plan.Token, Confirm: "one"})
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Contains(t, rec.Body.String(), "confirm to finish it")
	ops := srv.ops.List(authz.Principal{User: "someone-administrator", Role: authz.RoleAdministrator, Authenticated: true})
	require.Len(t, ops, 1)
	assert.Equal(t, operation.Failed, ops[0].State)
	assert.Equal(t, "one", ops[0].FeedID)
}

// A deletion holds the Recovery Vault's key, so it cannot start beside a backup or a restore.
func TestFeedDeletionWaitsForRecoveryVaultOperations(t *testing.T) {
	deletion := &fakeDeletion{plan: retiredFeedPlan("one")}
	srv, signIn := deletionServer(t, deletion)
	admin := signIn(authz.RoleAdministrator)
	plan := readDeletionPlan(t, srv, admin, "one")
	srv.ops.Join("recovery-vault", operation.Spec{Kind: "recovery-backup", Label: "Create encrypted backup"})
	rec := sendJSON(t, srv, "POST /api/v1/feeds/one/delete", admin, safeguard.Request{Token: plan.Token, Confirm: "one"})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Create encrypted backup")
	assert.Zero(t, deletion.runs)
}

func TestRestoreIsRefusedOnceDeletionStarted(t *testing.T) {
	ctx := context.Background()
	var store *mgmtstore.Store
	srv, signIn := fullServerWith(t, nil, func(_ *Options, s *mgmtstore.Store) { store = s })
	require.NoError(t, store.Import(ctx, "config.toml", []mgmtstore.ImportedFeed{{ID: "one", Settings: `url = "https://example.com/one"`}}, ""))
	retired, err := store.SetFeedRetired(ctx, "one", 1, true)
	require.NoError(t, err)
	_, err = store.MarkFeedDeleting(ctx, "one", retired.Revision)
	require.NoError(t, err)
	admin := signIn(authz.RoleAdministrator)
	planRec := serve(srv, requestFor("GET /api/v1/retirement", admin))
	var body struct {
		Feeds []retirementPlan `json:"feeds"`
	}
	require.NoError(t, json.Unmarshal(planRec.Body.Bytes(), &body))
	require.True(t, body.Feeds[0].Feed.Deleting(), "the plan shows the deletion has started")
	rec := sendJSON(t, srv, "POST /api/v1/feeds/one/restore", admin, map[string]any{"token": body.Feeds[0].Token, "confirmed": true})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "cannot be restored")
	state, err := store.FeedLifecycle(ctx, "one")
	require.NoError(t, err)
	assert.True(t, state.Retired())
}
