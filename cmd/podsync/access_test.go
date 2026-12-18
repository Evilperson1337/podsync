package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
)

func TestLoadConfigReadsGroupMapping(t *testing.T) {
	data := []byte(`
[feeds.news]
url = "https://www.youtube.com/channel/SYNTHETIC"

[access]
administrator_groups = ["podsync-admins"]
listener_groups = ["family"]
`)
	cfg, err := loadConfigData(filepath.Join(t.TempDir(), "config.toml"), data)
	require.NoError(t, err)
	mapping := cfg.Access.Mapping()
	assert.Equal(t, authz.RoleAdministrator, authz.RoleForGroups([]string{"podsync-admins"}, mapping))
	assert.Equal(t, authz.RoleListener, authz.RoleForGroups([]string{"family"}, mapping))
	assert.Equal(t, authz.RoleNone, authz.RoleForGroups([]string{"strangers"}, mapping))
}

func TestLoadConfigRejectsEmptyGroupName(t *testing.T) {
	data := []byte(`
[feeds.news]
url = "https://www.youtube.com/channel/SYNTHETIC"

[access]
listener_groups = ["family", " "]
`)
	_, err := loadConfigData(filepath.Join(t.TempDir(), "config.toml"), data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "access.listener_groups")
}

func TestGroupMappingIsDeploymentOwned(t *testing.T) {
	tier, ok := tierOf("access.administrator_groups")
	require.True(t, ok)
	assert.Equal(t, tierDeployment, tier, "group mapping is read-only in the admin UI")
}
