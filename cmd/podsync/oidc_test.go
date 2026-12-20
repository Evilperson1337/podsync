package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const oidcBase = `
[feeds.news]
url = "https://www.youtube.com/channel/SYNTHETIC"
`

func TestLoadConfigReadsOIDC(t *testing.T) {
	t.Setenv("PODSYNC_TEST_OIDC_SECRET", "s3cret")
	cfg, err := loadConfigData(filepath.Join(t.TempDir(), "config.toml"), []byte(oidcBase+`
[oidc]
issuer_url = "https://keycloak.example.test/realms/podsync"
client_id = "podsync"
client_secret = "env:PODSYNC_TEST_OIDC_SECRET"
admin_redirect_url = "https://admin.example.test/api/v1/oidc/callback"
`))
	require.NoError(t, err)
	assert.True(t, cfg.OIDC.Enabled())
	client, err := newOIDCClient(cfg.OIDC)
	require.NoError(t, err)
	assert.NotNil(t, client)
}

func TestOIDCValidation(t *testing.T) {
	cases := map[string]string{
		"missing client_id": `
[oidc]
issuer_url = "https://keycloak.example.test/realms/podsync"
admin_redirect_url = "https://admin.example.test/api/v1/oidc/callback"
`,
		"issuer not a URL": `
[oidc]
issuer_url = "keycloak"
client_id = "podsync"
admin_redirect_url = "https://admin.example.test/api/v1/oidc/callback"
`,
		"missing redirect": `
[oidc]
issuer_url = "https://keycloak.example.test/realms/podsync"
client_id = "podsync"
`,
	}
	for name, section := range cases {
		_, err := loadConfigData(filepath.Join(t.TempDir(), "config.toml"), []byte(oidcBase+section))
		assert.Error(t, err, name)
	}
}

func TestOIDCOffWhenNoIssuer(t *testing.T) {
	client, err := newOIDCClient(OIDCConfig{})
	require.NoError(t, err)
	assert.Nil(t, client)
}

func TestResolveSecretValue(t *testing.T) {
	t.Setenv("PODSYNC_TEST_SECRET", " from-env ")
	value, literal, err := resolveSecretValue("oidc.client_secret", "env:PODSYNC_TEST_SECRET")
	require.NoError(t, err)
	assert.Equal(t, "from-env", value)
	assert.False(t, literal)

	path := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(path, []byte("from-file\n"), 0o600))
	value, literal, err = resolveSecretValue("oidc.client_secret", "file:"+path)
	require.NoError(t, err)
	assert.Equal(t, "from-file", value)
	assert.False(t, literal)

	value, literal, err = resolveSecretValue("oidc.client_secret", "plain")
	require.NoError(t, err)
	assert.Equal(t, "plain", value)
	assert.True(t, literal, "a literal value is reported so it can be warned about")

	_, _, err = resolveSecretValue("oidc.client_secret", "env:PODSYNC_TEST_UNSET_SECRET")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "PODSYNC_TEST_UNSET_SECRET")
}

// A broken secret reference stops startup, since sign-in could never work.
func TestOIDCClientNeedsItsSecret(t *testing.T) {
	_, err := newOIDCClient(OIDCConfig{IssuerURL: "https://idp.example.test", ClientID: "podsync", ClientSecret: "env:PODSYNC_TEST_UNSET_SECRET", AdminRedirectURL: "https://admin.example.test/api/v1/oidc/callback"})
	assert.Error(t, err)
}

func TestOIDCSecretIsASecretSetting(t *testing.T) {
	tier, ok := tierOf("oidc.client_secret")
	require.True(t, ok)
	assert.Equal(t, tierSecret, tier)
	tier, ok = tierOf("oidc.issuer_url")
	require.True(t, ok)
	assert.Equal(t, tierDeployment, tier)
}
