package admin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/netpolicy"
)

type fakePublicationTools struct{ rebuilt string }

func (f *fakePublicationTools) RebuildPublication(_ context.Context, id string) error {
	f.rebuilt = id
	return nil
}
func (*fakePublicationTools) Probe(context.Context, string) (netpolicy.ProbeResult, error) {
	return netpolicy.ProbeResult{}, netpolicy.ErrDenied
}

func TestPublicationComparisonAndRestrictedProbeAPI(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	store := srv.opts.Publications.(*mgmtstore.Store)
	before, err := store.BeginPublication(t.Context(), "show", "rss", "<rss>before</rss>")
	require.NoError(t, err)
	require.NoError(t, store.FinishPublication(t.Context(), before, true))
	after, err := store.BeginPublication(t.Context(), "show", "rss", "<rss>after</rss>")
	require.NoError(t, err)
	require.NoError(t, store.FinishPublication(t.Context(), after, true))
	comparison := serve(srv, requestFor(fmt.Sprintf("GET /api/v1/publications/compare?before=%d&after=%d", before, after), cookie))
	require.Equal(t, http.StatusOK, comparison.Code, comparison.Body.String())
	assert.Contains(t, comparison.Body.String(), `"changed":true`)
	assert.Contains(t, comparison.Body.String(), "before")
	opml, err := store.BeginPublication(t.Context(), "", "opml", "<opml/>")
	require.NoError(t, err)
	invalid := serve(srv, requestFor(fmt.Sprintf("GET /api/v1/publications/compare?before=%d&after=%d", before, opml), cookie))
	assert.Equal(t, http.StatusUnprocessableEntity, invalid.Code)
	probe := requestFor("POST /api/v1/publications/probe", cookie)
	probe.Body = io.NopCloser(strings.NewReader(`{"url":"http://127.0.0.1/secret"}`))
	denied := serve(srv, probe)
	assert.Equal(t, http.StatusUnprocessableEntity, denied.Code)
	assert.Contains(t, denied.Body.String(), "outbound policy")
	tools := srv.opts.PublicationRebuilder.(*fakePublicationTools)
	rebuilt := func() int {
		if tools.rebuilt == "" {
			return 0
		}
		return 1
	}
	list := serve(srv, requestFor("GET /api/v1/publications?feed_id=show", cookie))
	token := readSeal(t, list).Token
	assertPlainRefusals(t, srv, "POST /api/v1/feeds/show/publications/rebuild", cookie, token, rebuilt)
	newer, err := store.BeginPublication(t.Context(), "show", "rss", "<rss>newer</rss>")
	require.NoError(t, err)
	require.NoError(t, store.FinishPublication(t.Context(), newer, true))
	rec := sendJSON(t, srv, "POST /api/v1/feeds/show/publications/rebuild", cookie, map[string]any{"confirmed": true, "token": token})
	assert.Equal(t, http.StatusConflict, rec.Code, "a revision published after the page loaded makes the token stale")
	token = readSeal(t, serve(srv, requestFor("GET /api/v1/publications?feed_id=show", cookie))).Token
	rec = sendJSON(t, srv, "POST /api/v1/feeds/show/publications/rebuild", cookie, map[string]any{"confirmed": true, "token": token})
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "show", tools.rebuilt)
}

func TestPublicationChangedRegion(t *testing.T) {
	removed, added := changedRegion("same\nbefore\ntail", "same\nafter\ntail")
	assert.Equal(t, "before", removed)
	assert.Equal(t, "after", added)
	removed, added = changedRegion("same", "same")
	assert.Empty(t, removed)
	assert.Empty(t, added)
}
