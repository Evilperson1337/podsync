package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/override"
)

type metadataPublisher struct{ calls []string }

func (p *metadataPublisher) RepublishMetadata(_ context.Context, feedID string) error {
	p.calls = append(p.calls, feedID)
	return nil
}

func TestMetadataReviewAPIApprovesOneFieldAndRejectsStaleDecision(t *testing.T) {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer store.Close()
	require.NoError(t, store.SaveManagement(ctx, mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	target := override.Target{FeedID: "show", EpisodeID: "ep"}
	require.NoError(t, store.SetReviewEnabled(ctx, "show", true))
	require.NoError(t, store.SaveReviewCandidates(ctx, "show", []string{"ep"}, []mgmtstore.Review{
		{Target: target, Field: override.FieldTitle, SourceValue: "Source", CandidateValue: "RSS"},
		{Target: target, Field: override.FieldDescription, SourceValue: "Old", CandidateValue: "New"},
	}))
	publisher := &metadataPublisher{}
	cfg := proxyConfig()
	cfg.ApplyDefaults()
	srv, err := New(Options{Config: cfg, Runtime: fakeRuntime{feeds: []FeedRuntime{{Config: &feed.Config{ID: "show"}}}}, Reviews: store, MetadataPublisher: publisher})
	require.NoError(t, err)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://admin.example.com"+path, strings.NewReader(body))
		req.RemoteAddr = "10.0.0.2:1"
		req.Header.Set("Remote-User", "alice")
		req.Header.Set(csrfHeader, "1")
		req.Header.Set("Content-Type", "application/json")
		return serve(srv, req)
	}
	path := "/api/v1/metadata-review/feeds/show/episodes/ep/title"
	rec := request(http.MethodPut, path, `{"status":"approved","revision":1}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"published":true`)
	assert.Equal(t, []string{"show"}, publisher.calls)
	value, ok, err := store.GetOverride(ctx, target, override.FieldTitle)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "RSS", value.Value)
	rec = request(http.MethodGet, "/api/v1/metadata-review", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"field":"description"`)
	assert.NotContains(t, rec.Body.String(), `"field":"title"`)
	rec = request(http.MethodPut, path, `{"status":"rejected","revision":1}`)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, apierror.KindConflict, errorKind(t, rec))
	assert.Equal(t, []string{"show"}, publisher.calls, "a stale decision must not republish")
}
