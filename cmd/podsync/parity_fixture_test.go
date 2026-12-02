package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	parityFixture = "testdata/parity/config.toml"
	parityGolden  = "testdata/parity/effective.json"
	parityEnvGold = "testdata/parity/effective-env.json"
)

// effectiveRecord is what the golden files hold: the loaded configuration, plus the SponsorBlock
// settings the runtime actually uses. Those are resolved from the nested table or, when it is
// empty, the legacy flat keys (feed.Custom.SponsorBlockConfig). The raw table alone would show
// a legacy-only feed as disabled.
type effectiveRecord struct {
	Settings             *Config                      `json:"settings"`
	ResolvedSponsorBlock map[string]feed.SponsorBlock `json:"resolved_sponsorblock"`
}

// effectiveSettings renders a loaded configuration as indented JSON, with secrets replaced by a
// placeholder. Secret values are never written to a golden file, even synthetic ones.
func effectiveSettings(t *testing.T, cfg *Config) []byte {
	t.Helper()
	for provider := range cfg.Tokens {
		cfg.Tokens[provider] = StringSlice{"<redacted>"}
	}
	if cfg.Admin.PasswordHash != "" {
		cfg.Admin.PasswordHash = "<redacted>"
	}
	if cfg.OIDC.ClientSecret != "" {
		cfg.OIDC.ClientSecret = "<redacted>"
	}
	record := effectiveRecord{Settings: cfg, ResolvedSponsorBlock: map[string]feed.SponsorBlock{}}
	for id, f := range cfg.Feeds {
		record.ResolvedSponsorBlock[id] = f.Custom.SponsorBlockConfig()
	}
	data, err := json.MarshalIndent(record, "", "  ")
	require.NoError(t, err)
	return append(data, '\n')
}

// checkGolden compares got with the file at path. Set PODSYNC_UPDATE_GOLDEN=1 to rewrite the file,
// and review the diff before committing it.
func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if os.Getenv("PODSYNC_UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.WriteFile(path, got, 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "golden file %s is missing; run with PODSYNC_UPDATE_GOLDEN=1", path)
	assert.Equal(t, string(want), string(got), "effective settings changed; review the diff before updating %s", path)
}

func TestParityFixtureEffectiveSettings(t *testing.T) {
	cfg, err := LoadConfig(parityFixture)
	require.NoError(t, err)
	require.Len(t, cfg.Feeds, 15, "the fixture defines 15 feeds")

	checkGolden(t, parityGolden, effectiveSettings(t, cfg))
}

func TestParityFixtureEnvOverrides(t *testing.T) {
	t.Setenv("PODSYNC__SERVER__PORT", "9000")
	t.Setenv("PODSYNC_YOUTUBE_API_KEY", "synthetic-env-key")

	cfg, err := LoadConfig(parityFixture)
	require.NoError(t, err)
	assert.Equal(t, 9000, cfg.Server.Port, "PODSYNC__ override beats the file")
	assert.Equal(t, StringSlice{"synthetic-env-key"}, cfg.Tokens["youtube"], "environment token replaces the file list")

	checkGolden(t, parityEnvGold, effectiveSettings(t, cfg))
}
