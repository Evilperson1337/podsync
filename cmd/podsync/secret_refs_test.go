package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
)

func TestResolveTokenReferencesFromEnvironment(t *testing.T) {
	t.Setenv("PODSYNC_TEST_YOUTUBE_KEYS", "key-one key-two")
	tokens := map[model.Provider]StringSlice{model.ProviderYoutube: {"env:PODSYNC_TEST_YOUTUBE_KEYS"}}

	literal, err := resolveTokenReferences(tokens)
	require.NoError(t, err)
	assert.Empty(t, literal)
	assert.Equal(t, StringSlice{"key-one", "key-two"}, tokens[model.ProviderYoutube], "a reference can hold several keys for rotation")
}

func TestResolveTokenReferencesFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vimeo.key")
	require.NoError(t, os.WriteFile(path, []byte("  file-key\n"), 0o600))
	tokens := map[model.Provider]StringSlice{model.ProviderVimeo: {"file:" + path}}

	literal, err := resolveTokenReferences(tokens)
	require.NoError(t, err)
	assert.Empty(t, literal)
	assert.Equal(t, StringSlice{"file-key"}, tokens[model.ProviderVimeo])
}

func TestResolveTokenReferencesReportsLiteralKeys(t *testing.T) {
	tokens := map[model.Provider]StringSlice{
		model.ProviderYoutube: {"literal-key"},
		model.ProviderVimeo:   {"env:PODSYNC_TEST_UNSET_VIMEO"},
	}
	t.Setenv("PODSYNC_TEST_UNSET_VIMEO", "vimeo-key")

	literal, err := resolveTokenReferences(tokens)
	require.NoError(t, err)
	assert.Equal(t, []model.Provider{model.ProviderYoutube}, literal, "only providers with literal keys are reported")
	assert.Equal(t, StringSlice{"literal-key"}, tokens[model.ProviderYoutube], "literal keys are kept as they are")
}

func TestResolveTokenReferencesErrorsNameTheSourceNotTheValue(t *testing.T) {
	t.Setenv("PODSYNC_TEST_EMPTY", "   ")
	_, err := resolveTokenReferences(map[model.Provider]StringSlice{model.ProviderYoutube: {"env:PODSYNC_TEST_EMPTY"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "PODSYNC_TEST_EMPTY")

	_, err = resolveTokenReferences(map[model.Provider]StringSlice{model.ProviderYoutube: {"env:PODSYNC_TEST_MISSING"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "PODSYNC_TEST_MISSING")

	missing := filepath.Join(t.TempDir(), "absent.key")
	_, err = resolveTokenReferences(map[model.Provider]StringSlice{model.ProviderVimeo: {"file:" + missing}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), missing)
}

func TestLoadConfigResolvesTokenReferences(t *testing.T) {
	t.Setenv("PODSYNC_TEST_LOAD_KEY", "loaded-key")
	data := []byte(`
[tokens]
youtube = ["env:PODSYNC_TEST_LOAD_KEY"]

[feeds.news]
url = "https://www.youtube.com/channel/SYNTHETIC"
`)
	cfg, err := loadConfigData(filepath.Join(t.TempDir(), "config.toml"), data)
	require.NoError(t, err)
	assert.Equal(t, StringSlice{"loaded-key"}, cfg.Tokens[model.ProviderYoutube])
}
