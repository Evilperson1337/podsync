package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateAllowedHooks(t *testing.T) {
	valid := HooksConfig{Allowed: []AllowedHook{
		{Name: "notify", Command: []string{"echo", "done"}, Timeout: 30},
		{Name: "shell-hook_2", Command: []string{"echo second"}, Shell: "sh"},
	}}
	assert.NoError(t, validateAllowedHooks(valid))

	cases := map[string]HooksConfig{
		"duplicate name": {Allowed: []AllowedHook{
			{Name: "notify", Command: []string{"a"}},
			{Name: "notify", Command: []string{"b"}},
		}},
		"name with spaces":  {Allowed: []AllowedHook{{Name: "Bad Name", Command: []string{"a"}}}},
		"empty name":        {Allowed: []AllowedHook{{Name: "", Command: []string{"a"}}}},
		"missing command":   {Allowed: []AllowedHook{{Name: "notify"}}},
		"negative timeout":  {Allowed: []AllowedHook{{Name: "notify", Command: []string{"a"}, Timeout: -1}}},
		"unsupported shell": {Allowed: []AllowedHook{{Name: "notify", Command: []string{"a"}, Shell: "zsh"}}},
	}
	for name, hooks := range cases {
		assert.Error(t, validateAllowedHooks(hooks), name)
	}
}

func TestLoadConfigReadsHookAllowList(t *testing.T) {
	data := []byte(`
[feeds.news]
url = "https://www.youtube.com/channel/SYNTHETIC"

[[hooks.allow]]
name = "notify"
command = ["echo", "done"]
timeout = 15
`)
	cfg, err := loadConfigData(filepath.Join(t.TempDir(), "config.toml"), data)
	require.NoError(t, err)
	require.Len(t, cfg.Hooks.Allowed, 1)
	assert.Equal(t, "notify", cfg.Hooks.Allowed[0].Name)
	assert.Equal(t, []string{"echo", "done"}, cfg.Hooks.Allowed[0].Command)
	assert.Equal(t, 15, cfg.Hooks.Allowed[0].Timeout)
}

func TestLoadConfigRejectsInvalidHookAllowList(t *testing.T) {
	data := []byte(`
[feeds.news]
url = "https://www.youtube.com/channel/SYNTHETIC"

[[hooks.allow]]
name = "notify"
`)
	_, err := loadConfigData(filepath.Join(t.TempDir(), "config.toml"), data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must define command")
}
