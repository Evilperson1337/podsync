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
	rebuild := requestFor("POST /api/v1/feeds/show/publications/rebuild", cookie)
	assert.Equal(t, http.StatusUnprocessableEntity, serve(srv, rebuild).Code)
	rebuild = requestFor("POST /api/v1/feeds/show/publications/rebuild", cookie)
	rebuild.Body = io.NopCloser(strings.NewReader(`{"confirmed":true}`))
	assert.Equal(t, http.StatusOK, serve(srv, rebuild).Code)
	assert.Equal(t, "show", srv.opts.PublicationRebuilder.(*fakePublicationTools).rebuilt)
}

func TestPublicationChangedRegion(t *testing.T) {
	removed, added := changedRegion("same\nbefore\ntail", "same\nafter\ntail")
	assert.Equal(t, "before", removed)
	assert.Equal(t, "after", added)
	removed, added = changedRegion("same", "same")
	assert.Empty(t, removed)
	assert.Empty(t, added)
}
