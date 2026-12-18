package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/services/admin"
)

type configEditorAPI struct {
	t   *testing.T
	fx  *storeFixture
	srv *admin.Server
}

func newConfigEditorAPI(t *testing.T, content string) *configEditorAPI {
	t.Helper()
	fx := newStoreFixture(t, content)
	srv, err := admin.New(admin.Options{Config: passwordAdmin(t, "pw"), Schema: testSchema(), Store: fx.store})
	require.NoError(t, err)
	return &configEditorAPI{t: t, fx: fx, srv: srv}
}

func (e *configEditorAPI) request(method, path string, body interface{}) *httptest.ResponseRecorder {
	e.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(e.t, err)
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, "http://admin.example.com"+path, reader)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Podsync-Admin", "1")
	req.Header.Set("Origin", "http://admin.example.com")
	req.RemoteAddr = "127.0.0.1:5000"
	req.SetBasicAuth("admin", "pw")
	rec := httptest.NewRecorder()
	e.srv.Handler.ServeHTTP(rec, req)
	return rec
}

func (e *configEditorAPI) snapshot() admin.ConfigSnapshot {
	e.t.Helper()
	rec := e.request(http.MethodGet, "/api/config", nil)
	require.Equal(e.t, http.StatusOK, rec.Code, rec.Body.String())
	var snapshot admin.ConfigSnapshot
	require.NoError(e.t, json.Unmarshal(rec.Body.Bytes(), &snapshot))
	return snapshot
}

func secretConfigContent(t *testing.T, hash string) string {
	t.Helper()
	return fmt.Sprintf(`
[server]
port = 8080

[tokens]
youtube = ["SYNTHETIC-TOKEN-1", "SYNTHETIC-TOKEN-2"]
vimeo = "SYNTHETIC-VIMEO"

[admin]
password_hash = %q

[oidc]
client_secret = "SYNTHETIC-OIDC"

[feeds]
  [feeds.show]
  url = "https://rumble.com/c/show"
`, hash)
}

func TestConfigStoreValidationAndSavePreviewMaskSecrets(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("a long enough password"), bcrypt.MinCost)
	require.NoError(t, err)
	fx := newStoreFixture(t, secretConfigContent(t, string(hash)))
	secrets := []string{"SYNTHETIC-TOKEN-1", "SYNTHETIC-TOKEN-2", "SYNTHETIC-VIMEO", "SYNTHETIC-OIDC", string(hash)}

	snapshot := fx.load(t)
	validation, err := fx.store.Validate(snapshot.Document)
	require.NoError(t, err)
	require.True(t, validation.Valid, validation.Errors)
	for _, secret := range secrets {
		assert.NotContains(t, validation.Preview, secret, "validate preview must not contain write-only secrets")
	}
	assert.Contains(t, validation.Preview, admin.SecretPlaceholder)

	snapshot = fx.load(t)
	snapshot.Document["feeds"].(map[string]interface{})["show"].(map[string]interface{})["cron_schedule"] = "bad"
	result, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.ErrorIs(t, err, admin.ErrInvalid)
	for _, secret := range secrets {
		assert.NotContains(t, result.Validation.Preview, secret, "invalid save preview must not contain write-only secrets")
	}
	assert.Contains(t, result.Validation.Preview, admin.SecretPlaceholder)
	for _, issue := range result.Validation.Errors {
		for _, secret := range secrets {
			assert.NotContains(t, issue.Message, secret)
		}
	}

	snapshot = fx.load(t)
	saved, err := fx.store.Save(snapshot.Document, snapshot.Version, "alice")
	require.NoError(t, err)
	for _, secret := range secrets {
		assert.NotContains(t, saved.Validation.Preview, secret, "save preview must not contain write-only secrets")
	}
}

func TestConfigAPIResponsesNeverDiscloseSecrets(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("a long enough password"), bcrypt.MinCost)
	require.NoError(t, err)
	editor := newConfigEditorAPI(t, secretConfigContent(t, string(hash)))
	secrets := []string{"SYNTHETIC-TOKEN-1", "SYNTHETIC-TOKEN-2", "SYNTHETIC-VIMEO", "SYNTHETIC-OIDC", string(hash)}

	rec := editor.request(http.MethodGet, "/api/config", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, secret := range secrets {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	var snapshot admin.ConfigSnapshot
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &snapshot))
	tokens := snapshot.Document["tokens"].(map[string]interface{})
	assert.Equal(t, admin.SecretPlaceholder, tokens["youtube"])
	assert.Equal(t, admin.SecretPlaceholder, tokens["vimeo"])
	assert.Equal(t, admin.SecretPlaceholder, snapshot.Document["admin"].(map[string]interface{})["password_hash"])
	assert.Equal(t, admin.SecretPlaceholder, snapshot.Document["oidc"].(map[string]interface{})["client_secret"])

	rec = editor.request(http.MethodPost, "/api/config/validate", map[string]interface{}{"document": snapshot.Document})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, secret := range secrets {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	var validation admin.Validation
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &validation))
	assert.True(t, validation.Valid, validation.Errors)
	assert.Contains(t, validation.Preview, admin.SecretPlaceholder)

	rec = editor.request(http.MethodPut, "/api/config", map[string]interface{}{"document": snapshot.Document, "version": snapshot.Version})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, secret := range secrets {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	var saved admin.SaveResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))
	assert.Contains(t, saved.Validation.Preview, admin.SecretPlaceholder)

	// An invalid save still returns validation and preview, both masked.
	writes := editor.snapshot()
	writes.Document["feeds"].(map[string]interface{})["show"].(map[string]interface{})["cron_schedule"] = "bad"
	rec = editor.request(http.MethodPut, "/api/config", map[string]interface{}{"document": writes.Document, "version": writes.Version})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	for _, secret := range secrets {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	var failure struct {
		Error      string            `json:"error"`
		Validation *admin.Validation `json:"validation"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &failure))
	require.NotNil(t, failure.Validation)
	require.NotEmpty(t, failure.Validation.Errors)
	assert.Equal(t, []string{"feeds", "show", "cron_schedule"}, failure.Validation.Errors[0].Path)

	// Import with no secrets in the file must not return the current secrets.
	rec = editor.request(http.MethodPost, "/api/config/import", map[string]string{"content": "[server]\nport = 9100\n"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, secret := range secrets {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	var imported struct {
		Document map[string]interface{} `json:"document"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &imported))
	assert.Equal(t, admin.SecretPlaceholder, imported.Document["tokens"].(map[string]interface{})["youtube"])
	assert.Equal(t, admin.SecretPlaceholder, imported.Document["admin"].(map[string]interface{})["password_hash"])
	assert.Equal(t, admin.SecretPlaceholder, imported.Document["oidc"].(map[string]interface{})["client_secret"])

	// Secret values in an imported file are write-only too and are not echoed back.
	importedContent := "[tokens]\nyoutube = [\"SYNTHETIC-IMPORT-TOKEN\"]\nvimeo = \"SYNTHETIC-IMPORT-VIMEO\"\n[admin]\npassword_hash = \"SYNTHETIC-IMPORT-HASH\"\n[oidc]\nclient_secret = \"SYNTHETIC-IMPORT-OIDC\"\n"
	rec = editor.request(http.MethodPost, "/api/config/import", map[string]string{"content": importedContent})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "SYNTHETIC-IMPORT")
	for _, secret := range secrets {
		assert.NotContains(t, rec.Body.String(), secret)
	}
}

func TestConfigAPIRejectsUnsafeFeedIDAndExtension(t *testing.T) {
	editor := newConfigEditorAPI(t, storeBaseConfig)

	snapshot := editor.snapshot()
	snapshot.Document["feeds"].(map[string]interface{})["../escape"] = map[string]interface{}{
		"url":           "https://rumble.com/c/escape",
		"cron_schedule": "0 0 1 1 *",
	}
	rec := editor.request(http.MethodPut, "/api/config", map[string]interface{}{"document": snapshot.Document, "version": snapshot.Version})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	var failure struct {
		Validation *admin.Validation `json:"validation"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &failure))
	require.NotNil(t, failure.Validation)
	require.NotEmpty(t, failure.Validation.Errors)
	assert.Equal(t, []string{"feeds", "../escape"}, failure.Validation.Errors[0].Path)
	assert.NotContains(t, editor.fx.storedFeeds(t), "../escape")
	assert.Equal(t, storeBaseConfig, editor.fx.fileContent(t))

	snapshot = editor.snapshot()
	show := snapshot.Document["feeds"].(map[string]interface{})["show"].(map[string]interface{})
	show["format"] = "custom"
	show["custom_format"] = map[string]interface{}{"youtube_dl_format": "bestaudio", "extension": "../m4a"}
	rec = editor.request(http.MethodPut, "/api/config", map[string]interface{}{"document": snapshot.Document, "version": snapshot.Version})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &failure))
	require.NotNil(t, failure.Validation)
	require.NotEmpty(t, failure.Validation.Errors)
	assert.Equal(t, []string{"feeds", "show", "custom_format", "extension"}, failure.Validation.Errors[0].Path)
	assert.Equal(t, storeBaseConfig, editor.fx.fileContent(t))

	// Valid existing-style IDs and extensions are accepted.
	snapshot = editor.snapshot()
	for _, id := range []string{"my show", "news.daily"} {
		snapshot.Document["feeds"].(map[string]interface{})[id] = map[string]interface{}{
			"url":           "https://rumble.com/c/" + strings.ReplaceAll(id, " ", "-"),
			"format":        "custom",
			"custom_format": map[string]interface{}{"youtube_dl_format": "bestaudio", "extension": "m4a"},
		}
	}
	rec = editor.request(http.MethodPut, "/api/config", map[string]interface{}{"document": snapshot.Document, "version": snapshot.Version})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	stored := editor.fx.storedFeeds(t)
	assert.Contains(t, stored, "my show")
	assert.Contains(t, stored, "news.daily")
}
