package admin

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

type fakeLedger struct {
	action   string
	actor    string
	revision int64
	err      error
}

func (f *fakeLedger) EpisodeLedger(context.Context, string) ([]update.LedgerEpisode, error) {
	return []update.LedgerEpisode{{ID: "ep", Status: model.EpisodeNew, ReasonCode: model.ReasonPageSizeLimit, Reason: "GET https://example.com/?key=SECRET failed"}}, nil
}

func (f *fakeLedger) ChangeLedgerEpisode(_ context.Context, _, _, action, actor string, revision int64) (update.LedgerChange, error) {
	f.action, f.actor, f.revision = action, actor, revision
	return update.LedgerChange{EpisodePolicy: mgmtstore.EpisodePolicy{Revision: 2}, Published: true}, f.err
}

func TestLedgerActionRequiresConfirmationAndRevision(t *testing.T) {
	srv, _ := newSignatureServer(t, &fakeSignatureJobs{})
	ledger := &fakeLedger{}
	srv.opts.Ledger = ledger
	srv, err := New(srv.opts)
	require.NoError(t, err)
	get := serve(srv, editorRequest(http.MethodGet, "/api/v1/feeds/show/ledger", "", false))
	require.Equal(t, http.StatusOK, get.Code)
	assert.Contains(t, get.Body.String(), "page_size_limit")
	assert.NotContains(t, get.Body.String(), "SECRET")
	for _, body := range []string{`{"action":"protect","revision":0}`, `{"action":"protect","confirmed":true}`} {
		response := serve(srv, editorRequest(http.MethodPut, "/api/v1/feeds/show/ledger/ep", body, true))
		assert.Equal(t, http.StatusUnprocessableEntity, response.Code)
		assert.Empty(t, ledger.action)
	}
	body := `{"action":"protect","revision":0,"confirmed":true}`
	assert.Equal(t, http.StatusForbidden, serve(srv, editorRequest(http.MethodPut, "/api/v1/feeds/show/ledger/ep", body, false)).Code)
	response := serve(srv, editorRequest(http.MethodPut, "/api/v1/feeds/show/ledger/ep", body, true))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, "protect", ledger.action)
	assert.NotEmpty(t, ledger.actor)
	ledger.err = mgmtstore.ErrEpisodePolicyConflict
	response = serve(srv, editorRequest(http.MethodPut, "/api/v1/feeds/show/ledger/ep", body, true))
	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Contains(t, response.Body.String(), `"current_revision":"2"`)
}
