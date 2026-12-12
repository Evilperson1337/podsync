package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// documentStore keeps one configuration document and bumps its version on every save that
// changes it, the way the real editor store does.
type documentStore struct {
	mu       sync.Mutex
	document map[string]any
	version  int
	invalid  *Validation
}

func (d *documentStore) Load() (ConfigSnapshot, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return ConfigSnapshot{Version: fmt.Sprint(d.version), Document: roundTrip(d.document)}, nil
}

func (d *documentStore) Validate(map[string]any) (Validation, error) {
	return Validation{Valid: true}, nil
}

func (d *documentStore) Save(document map[string]any, version, _ string) (SaveResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if version != fmt.Sprint(d.version) {
		return SaveResult{}, ErrConflict
	}
	if d.invalid != nil {
		return SaveResult{Validation: *d.invalid}, ErrInvalid
	}
	d.document = roundTrip(document)
	d.version++
	return SaveResult{Version: fmt.Sprint(d.version)}, nil
}

func (d *documentStore) Backups() ([]Backup, error)                         { return nil, nil }
func (d *documentStore) Restore(string, string, string) (SaveResult, error) { return SaveResult{}, nil }
func (d *documentStore) Render(map[string]any) ([]byte, error)              { return nil, nil }
func (d *documentStore) Parse([]byte) (map[string]any, error)               { return nil, nil }

// feed returns the stored table of a feed, numbers as plain float64.
func (d *documentStore) feed(id string) map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.document["feeds"].(map[string]any)[id].(map[string]any)
}

func (d *documentStore) setFeedValue(id string, field string, value any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	setPath(d.document["feeds"].(map[string]any)[id].(map[string]any), strings.Split(field, "."), value)
	d.version++
}

func roundTrip(document map[string]any) map[string]any {
	data, _ := json.Marshal(document)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return out
}

type profileHarness struct {
	t        *testing.T
	srv      *Server
	config   *documentStore
	profiles *mgmtstore.Store
}

func newProfileHarness(t *testing.T) *profileHarness {
	t.Helper()
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	require.NoError(t, store.SaveManagement(ctx, mgmtstore.ManagementChanges{Upsert: []mgmtstore.FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	config := &documentStore{version: 1, document: map[string]any{
		"server": map[string]any{"port": 8080},
		"feeds": map[string]any{"show": map[string]any{
			"url":     "https://example.com/show",
			"silence": map[string]any{"enabled": true, "min_seconds": 5},
			"custom":  map[string]any{"title": "My show", "sponsorblock": map[string]any{"enabled": true, "categories": []any{"sponsor"}}},
		}},
	}}
	cfg := proxyConfig()
	cfg.ApplyDefaults()
	srv, err := New(Options{Config: cfg, Runtime: fakeRuntime{}, Store: config, Profiles: store})
	require.NoError(t, err)
	return &profileHarness{t: t, srv: srv, config: config, profiles: store}
}

func (h *profileHarness) do(method, path, body string) *httptest.ResponseRecorder {
	h.t.Helper()
	return serve(h.srv, editorRequest(method, path, body, true))
}

func (h *profileHarness) decode(rec *httptest.ResponseRecorder, into any) {
	h.t.Helper()
	require.NoError(h.t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
}

func (h *profileHarness) preview(profileID int64) ProfilePreview {
	h.t.Helper()
	rec := h.do(http.MethodGet, fmt.Sprintf("/api/v1/feeds/show/profile-preview?profile_id=%d", profileID), "")
	require.Equal(h.t, http.StatusOK, rec.Code, rec.Body.String())
	var preview ProfilePreview
	h.decode(rec, &preview)
	return preview
}

const talkProfile = `{"name": "Talk", "settings": {
	"silence.enabled": true, "silence.min_seconds": 3, "silence.keep_seconds": 0.25,
	"signature_rules": [{"file": "intro.wav", "action": "cut_before"}]
}}`

func TestProfileCopyIsPreviewedAndLaterProfileEditsLeaveTheFeedAlone(t *testing.T) {
	h := newProfileHarness(t)

	rec := h.do(http.MethodPost, "/api/v1/profiles", talkProfile)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created profileView
	h.decode(rec, &created)
	assert.Equal(t, int64(1), created.Revision)

	preview := h.preview(created.ID)
	assert.NotEmpty(t, preview.Token)
	byField := map[string]ProfileChange{}
	for _, change := range preview.Changes {
		byField[change.Field] = change
	}
	assert.Len(t, preview.Changes, 5, "%+v", preview.Changes)
	assert.EqualValues(t, 5, byField["silence.min_seconds"].Current)
	assert.EqualValues(t, 3, byField["silence.min_seconds"].Profile)
	assert.Equal(t, true, byField["custom.sponsorblock.enabled"].Current)
	assert.Nil(t, byField["custom.sponsorblock.enabled"].Profile, "the profile leaves SponsorBlock unset")
	assert.Nil(t, byField["signature_rules"].Current)
	assert.NotContains(t, byField, "silence.enabled", "equal values are not differences")
	assert.Equal(t, "My show", h.config.feed("show")["custom"].(map[string]any)["title"], "the preview writes nothing")
	assert.EqualValues(t, 5, h.config.feed("show")["silence"].(map[string]any)["min_seconds"])

	rec = h.do(http.MethodPost, "/api/v1/feeds/show/profile", fmt.Sprintf(`{"profile_id": %d, "preview_token": %q}`, created.ID, preview.Token))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	show := h.config.feed("show")
	assert.Equal(t, map[string]any{"enabled": true, "min_seconds": float64(3), "keep_seconds": 0.25}, show["silence"])
	assert.Equal(t, []any{map[string]any{"file": "intro.wav", "action": "cut_before"}}, show["signature_rules"])
	assert.Equal(t, map[string]any{"title": "My show"}, show["custom"], "other custom settings stay; SponsorBlock follows the profile")
	assert.Equal(t, "https://example.com/show", show["url"])

	rec = h.do(http.MethodGet, "/api/v1/feeds/show/profile", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var provenance struct{ Profile feedProfileView }
	h.decode(rec, &provenance)
	assert.Equal(t, "Talk", provenance.Profile.ProfileName)
	assert.Equal(t, int64(1), provenance.Profile.CopiedRevision)

	rec = h.do(http.MethodPut, fmt.Sprintf("/api/v1/profiles/%d", created.ID), `{"name": "Talk", "revision": 1, "settings": {"silence.enabled": false}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, show, h.config.feed("show"), "editing the profile does not change the feed that copied it")
	rec = h.do(http.MethodGet, "/api/v1/feeds/show/profile", "")
	h.decode(rec, &provenance)
	assert.Equal(t, int64(1), provenance.Profile.CopiedRevision)
	assert.Equal(t, int64(2), provenance.Profile.ProfileRevision, "the feed can show that its profile moved on")

	again := h.preview(created.ID)
	assert.Len(t, again.Changes, 4, "updating from the profile previews the edit: %+v", again.Changes)
	assert.NotEqual(t, preview.Token, again.Token)
}

func TestProfileCopyRefusesAStalePreview(t *testing.T) {
	h := newProfileHarness(t)
	rec := h.do(http.MethodPost, "/api/v1/profiles", talkProfile)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created profileView
	h.decode(rec, &created)
	copyBody := func(token string) string {
		return fmt.Sprintf(`{"profile_id": %d, "preview_token": %q}`, created.ID, token)
	}

	// The profile changes after the preview.
	stale := h.preview(created.ID).Token
	rec = h.do(http.MethodPut, fmt.Sprintf("/api/v1/profiles/%d", created.ID), `{"name": "Talk", "revision": 1, "settings": {"silence.min_seconds": 9}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = h.do(http.MethodPost, "/api/v1/feeds/show/profile", copyBody(stale))
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Equal(t, apierror.KindConflict, errorKind(t, rec))

	// The feed's processing settings change after the preview.
	stale = h.preview(created.ID).Token
	h.config.setFeedValue("show", "silence.min_seconds", 7)
	before := h.config.feed("show")
	rec = h.do(http.MethodPost, "/api/v1/feeds/show/profile", copyBody(stale))
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Equal(t, before, h.config.feed("show"), "a stale preview writes nothing")
	_, ok, err := h.profiles.FeedProfile(context.Background(), "show")
	require.NoError(t, err)
	assert.False(t, ok, "and records no provenance")

	// A change to an unrelated setting does not make the preview stale.
	fresh := h.preview(created.ID).Token
	h.config.setFeedValue("show", "custom.title", "Renamed")
	rec = h.do(http.MethodPost, "/api/v1/feeds/show/profile", copyBody(fresh))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "Renamed", h.config.feed("show")["custom"].(map[string]any)["title"])
	assert.EqualValues(t, 9, h.config.feed("show")["silence"].(map[string]any)["min_seconds"])

	rec = h.do(http.MethodPost, "/api/v1/feeds/show/profile", fmt.Sprintf(`{"profile_id": %d}`, created.ID))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "copying needs a preview")
}

func TestProfileCopyReportsWhatTheFeedRefuses(t *testing.T) {
	h := newProfileHarness(t)
	rec := h.do(http.MethodPost, "/api/v1/profiles", talkProfile)
	require.Equal(t, http.StatusCreated, rec.Code)
	var created profileView
	h.decode(rec, &created)
	h.config.invalid = &Validation{Errors: []ValidationIssue{Issue("signature file \"intro.wav\" is not accessible", "feeds", "show", "signature_rules", "0", "file")}}
	token := h.preview(created.ID).Token
	rec = h.do(http.MethodPost, "/api/v1/feeds/show/profile", fmt.Sprintf(`{"profile_id": %d, "preview_token": %q}`, created.ID, token))
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), `"signature_rules.0.file"`)
	assert.Contains(t, rec.Body.String(), "not accessible")
}

func TestProfileRequestsAreValidated(t *testing.T) {
	h := newProfileHarness(t)
	for name, body := range map[string]string{
		"unknown field":   `{"name": "X", "settings": {"url": "https://example.com"}}`,
		"wrong type":      `{"name": "X", "settings": {"silence.enabled": "yes"}}`,
		"bad category":    `{"name": "X", "settings": {"custom.sponsorblock.categories": ["ads"]}}`,
		"bad silence":     `{"name": "X", "settings": {"silence.threshold_db": 10}}`,
		"bad rule":        `{"name": "X", "settings": {"signature_rules": [{"file": "a.wav", "action": "explode"}]}}`,
		"unknown in rule": `{"name": "X", "settings": {"signature_rules": [{"file": "a.wav", "action": "cut_before", "extra": 1}]}}`,
		"no name":         `{"name": " ", "settings": {}}`,
	} {
		rec := h.do(http.MethodPost, "/api/v1/profiles", body)
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "%s: %s", name, rec.Body.String())
	}
	rec := h.do(http.MethodPost, "/api/v1/profiles", talkProfile)
	require.Equal(t, http.StatusCreated, rec.Code)
	rec = h.do(http.MethodPost, "/api/v1/profiles", talkProfile)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "names are unique")
	rec = h.do(http.MethodPut, "/api/v1/profiles/1", `{"name": "Talk", "settings": {}}`)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "an edit names the revision it read")
	rec = h.do(http.MethodPut, "/api/v1/profiles/1", `{"name": "Talk", "revision": 5, "settings": {}}`)
	assert.Equal(t, http.StatusConflict, rec.Code)
	rec = h.do(http.MethodGet, "/api/v1/feeds/missing/profile-preview?profile_id=1", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
	rec = h.do(http.MethodGet, "/api/v1/feeds/show/profile-preview?profile_id=99", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = h.do(http.MethodGet, "/api/v1/profiles", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var list struct{ Profiles []profileView }
	h.decode(rec, &list)
	require.Len(t, list.Profiles, 1)
	assert.JSONEq(t, `{"silence.enabled": true, "silence.min_seconds": 3, "silence.keep_seconds": 0.25, "signature_rules": [{"file": "intro.wav", "action": "cut_before"}]}`, string(list.Profiles[0].Settings))
	rec = h.do(http.MethodDelete, "/api/v1/profiles/1", "")
	assert.Equal(t, http.StatusNoContent, rec.Code)
	rec = h.do(http.MethodDelete, "/api/v1/profiles/1", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestProfilesAreForAdministratorsOnly(t *testing.T) {
	srv, signIn := fullServer(t, &fakeSignatureJobs{})
	for _, pattern := range []string{"GET /api/v1/profiles", "POST /api/v1/profiles", "PUT /api/v1/profiles/{profile}", "DELETE /api/v1/profiles/{profile}", "GET /api/v1/feeds/{id}/profile-preview", "POST /api/v1/feeds/{id}/profile"} {
		require.Contains(t, srv.routes, pattern)
		listener := serve(srv, requestFor(pattern, signIn(authz.RoleListener)))
		assert.Equal(t, http.StatusForbidden, listener.Code, pattern)
		assert.Equal(t, apierror.KindForbidden, errorKind(t, listener), pattern)
	}
}
