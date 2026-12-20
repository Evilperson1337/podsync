package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tomlLeafPaths lists every configuration path under t as a dotted TOML path. Maps contribute a
// "<id>" segment, and slices and scalars are leaves.
func tomlLeafPaths(t reflect.Type, prefix string, out *[]string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			field := t.Field(i)
			if field.PkgPath != "" {
				continue
			}
			name := strings.Split(field.Tag.Get("toml"), ",")[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = strings.ToLower(field.Name)
			}
			tomlLeafPaths(field.Type, joinPath(prefix, name), out)
		}
	case reflect.Map:
		tomlLeafPaths(t.Elem(), joinPath(prefix, "<id>"), out)
	default:
		*out = append(*out, prefix)
	}
}

func joinPath(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// Every configuration path must have exactly one owner. A new field without an entry in
// settingTiers fails here, so ownership cannot drift silently.
func TestEverySettingHasOneTier(t *testing.T) {
	var paths []string
	tomlLeafPaths(reflect.TypeOf(Config{}), "", &paths)
	require.NotEmpty(t, paths)

	var missing []string
	for _, path := range paths {
		if _, ok := tierOf(path); !ok {
			missing = append(missing, path)
		}
	}
	assert.Empty(t, missing, "settings with no tier in settingTiers")
}

func TestTierOfExamples(t *testing.T) {
	cases := map[string]settingTier{
		"server.port":                         tierDeployment,
		"storage.local.data_dir":              tierDeployment,
		"database.dir":                        tierDeployment,
		"log.filename":                        tierDeployment,
		"admin.port":                          tierDeployment,
		"admin.password_hash":                 tierSecret,
		"tokens.youtube":                      tierSecret,
		"providers.rumble.cookies_file":       tierSecret,
		"signatures.root_dir":                 tierDeployment,
		"audiobookshelf.podcast_root":         tierDeployment,
		"hooks.allow":                         tierDeployment,
		"downloader.custom_binary":            tierDeployment,
		"downloader.self_update":              tierManagement,
		"downloader.timeout":                  tierManagement,
		"cleanup.keep_last":                   tierManagement,
		"feeds.news.url":                      tierManagement,
		"feeds.news.audiobookshelf.directory": tierManagement,
	}
	for path, want := range cases {
		got, ok := tierOf(path)
		assert.True(t, ok, path)
		assert.Equal(t, want, got, path)
	}
}

func TestTierOfUnknownPath(t *testing.T) {
	_, ok := tierOf("nonexistent.setting")
	assert.False(t, ok)
}
