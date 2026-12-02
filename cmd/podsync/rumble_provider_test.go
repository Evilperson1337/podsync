package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/services/update"
)

const testRumbleCookies = "# Netscape HTTP Cookie File\n.rumble.com\tTRUE\t/\tTRUE\t4102444800\tu_s\tsecret-session-value\n"

func writeRumbleCookies(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rumble.cookies.txt")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestValidateRumbleProvider(t *testing.T) {
	expired := "# Netscape HTTP Cookie File\n.rumble.com\tTRUE\t/\tTRUE\t1000000000\tu_s\told\n"
	tests := []struct {
		name    string
		path    string
		wantErr string
	}{
		{"unset", "", ""},
		{"valid", writeRumbleCookies(t, testRumbleCookies), ""},
		{"only expired cookies is a warning, not an error", writeRumbleCookies(t, expired), ""},
		{"missing file", filepath.Join(t.TempDir(), "missing.txt"), "cannot read the Rumble cookies file"},
		{"not netscape format", writeRumbleCookies(t, `[{"name":"u_s","value":"secret-session-value"}]`), "not a Netscape cookies.txt file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{}
			cfg.Providers.Rumble.CookiesFile = tt.path
			err := cfg.validateRumbleProvider()
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.NotContains(t, err.Error(), "secret-session-value", "errors must never echo cookie values")
			var fieldErr *configschema.FieldError
			require.True(t, errors.As(err, &fieldErr))
			assert.Equal(t, []string{"providers", "rumble", "cookies_file"}, fieldErr.Path)
		})
	}
}

func TestConfigReloaderAppliesRumbleCookiesFile(t *testing.T) {
	reloader, updater, _, path := newTestReloader(t, reloadBaseConfig)
	cookies := writeRumbleCookies(t, testRumbleCookies)

	withProvider := strings.Replace(reloadBaseConfig, "[feeds]", "[providers.rumble]\ncookies_file = \""+filepath.ToSlash(cookies)+"\"\n\n[feeds]", 1)
	require.NoError(t, os.WriteFile(path, []byte(withProvider), 0o644))
	_, err := reloader.Reload("test")
	require.NoError(t, err)
	assert.Equal(t, filepath.ToSlash(cookies), updater.rumbleCookiesFile, "the cookies file is applied without a restart")
	assert.Empty(t, restartOnlyChanges(reloader.startupConfig(), reloader.Current()))
}

type fakeSessionChecker struct {
	check update.RumbleSessionCheck
	ok    bool
}

func (f fakeSessionChecker) LastRumbleSessionCheck() (update.RumbleSessionCheck, bool) {
	return f.check, f.ok
}

func TestAdminRuntimeRumbleSession(t *testing.T) {
	reloader, _, _, _ := newTestReloader(t, reloadBaseConfig)
	reloader.current.Providers.Rumble.CookiesFile = "/secrets/rumble.txt"

	session := adminRuntime{reloader: reloader}.RumbleSession()
	assert.Equal(t, "/secrets/rumble.txt", session.CookiesFile)
	assert.Nil(t, session.LastCheck, "no checker means nothing has been checked")

	checkedAt := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	session = adminRuntime{reloader: reloader, sessions: fakeSessionChecker{
		check: update.RumbleSessionCheck{CheckedAt: checkedAt, FeedID: "show", PremiumAccess: true}, ok: true,
	}}.RumbleSession()
	require.NotNil(t, session.LastCheck)
	assert.Equal(t, checkedAt, session.LastCheck.CheckedAt)
	assert.Equal(t, "show", session.LastCheck.FeedID)
	assert.True(t, session.LastCheck.PremiumAccess)
}
