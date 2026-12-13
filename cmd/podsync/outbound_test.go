package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOutboundPolicyIsDeploymentOwnedAndValidated(t *testing.T) {
	_, err := loadConfigData("config.toml", []byte("[outbound]\nallowed_origins=['https://example.test/path']\n"))
	require.Error(t, err)
	_, err = loadConfigData("config.toml", []byte("[outbound]\nprivate_cidrs=['not-a-cidr']\n"))
	require.Error(t, err)
	config, err := loadConfigData("config.toml", []byte("[outbound]\nallowed_origins=['https://example.test']\nprivate_cidrs=['127.0.0.1/32']\n"))
	require.NoError(t, err)
	require.Len(t, config.Outbound.AllowedOrigins, 1)
	tier, ok := tierOf("outbound.private_cidrs")
	require.True(t, ok)
	require.Equal(t, tierDeployment, tier)
}
