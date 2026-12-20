package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

const sessionCookies = "# Netscape HTTP Cookie File\n" +
	".rumble.com\tTRUE\t/\tTRUE\t4102444800\tu_s\tsecret-session-value\n" +
	".rumble.com\tTRUE\t/\tTRUE\t4000000000\te_s\tx\n" +
	".rumble.com\tTRUE\t/\tTRUE\t3900000000\t__cf_bm\tx\n" +
	".rumble.com\tTRUE\t/\tTRUE\t1000000000\told\tx\n"

func writeSessionFile(t *testing.T, content string, mode os.FileMode, modTime time.Time) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rumble.cookies.txt")
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
	require.NoError(t, os.Chmod(path, mode))
	require.NoError(t, os.Chtimes(path, modTime, modTime))
	return path
}

func TestBuildRumbleSessionStatus(t *testing.T) {
	now := time.Now()
	fileTime := now.Add(-time.Hour)
	valid := writeSessionFile(t, sessionCookies, 0o600, fileTime)
	after := func(premium bool) *RumbleSessionCheck {
		return &RumbleSessionCheck{CheckedAt: fileTime.Add(time.Minute), FeedID: "show", PremiumAccess: premium}
	}

	tests := []struct {
		name      string
		session   RumbleSession
		rumble    bool
		wantState string
	}{
		{"no session and no rumble feeds", RumbleSession{}, false, ""},
		{"no session with rumble feeds", RumbleSession{}, true, RumbleSessionNone},
		{"missing file", RumbleSession{CookiesFile: filepath.Join(t.TempDir(), "missing.txt")}, true, RumbleSessionError},
		{"not netscape", RumbleSession{CookiesFile: writeSessionFile(t, `[{"name":"u_s","value":"secret-session-value"}]`, 0o600, fileTime)}, true, RumbleSessionError},
		{"all expired", RumbleSession{CookiesFile: writeSessionFile(t, "# Netscape HTTP Cookie File\n.rumble.com\tTRUE\t/\tTRUE\t1000000000\tu_s\tx\n", 0o600, fileTime)}, true, RumbleSessionExpired},
		{"never checked", RumbleSession{CookiesFile: valid}, false, RumbleSessionUnchecked},
		{"entitled", RumbleSession{CookiesFile: valid, LastCheck: after(true)}, true, RumbleSessionEntitled},
		{"no premium", RumbleSession{CookiesFile: valid, LastCheck: after(false)}, true, RumbleSessionNoPremium},
		{"file replaced after the check", RumbleSession{CookiesFile: valid, LastCheck: &RumbleSessionCheck{CheckedAt: fileTime.Add(-time.Minute)}}, true, RumbleSessionUnchecked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := buildRumbleSessionStatus(tt.session, tt.rumble, now)
			if tt.wantState == "" {
				assert.Nil(t, status)
				return
			}
			require.NotNil(t, status)
			assert.Equal(t, tt.wantState, status.State)
			assert.NotEmpty(t, status.Message)
			assert.NotContains(t, status.Message, "secret-session-value", "cookie values must never reach the dashboard")
		})
	}
}

func TestBuildRumbleSessionStatusDetails(t *testing.T) {
	now := time.Now()
	path := writeSessionFile(t, sessionCookies, 0o600, now.Add(-time.Hour))
	checkedAt := now.Add(-time.Minute)

	status := buildRumbleSessionStatus(RumbleSession{CookiesFile: path, LastCheck: &RumbleSessionCheck{CheckedAt: checkedAt, FeedID: "show", PremiumAccess: true}}, true, now)
	require.NotNil(t, status)
	assert.Equal(t, path, status.CookiesFile)
	assert.Equal(t, 3, status.Cookies)
	assert.Equal(t, 1, status.ExpiredCookies)
	require.NotNil(t, status.EarliestExpiry)
	assert.Equal(t, time.Unix(4000000000, 0).UTC(), *status.EarliestExpiry, "Cloudflare's short-lived __cf_bm is not the session's expiry")
	require.NotNil(t, status.LastCheckAt)
	assert.True(t, checkedAt.Equal(*status.LastCheckAt))
	assert.Equal(t, "show", status.LastCheckFeed)
	assert.False(t, status.InsecurePermissions)
}

func TestBuildRumbleSessionStatusInsecurePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file mode bits are not meaningful on Windows")
	}
	path := writeSessionFile(t, sessionCookies, 0o644, time.Now())
	status := buildRumbleSessionStatus(RumbleSession{CookiesFile: path}, true, time.Now())
	require.NotNil(t, status)
	assert.True(t, status.InsecurePermissions)
}

func TestStatusEndpointReportsRumbleSession(t *testing.T) {
	cookies := writeSessionFile(t, sessionCookies, 0o600, time.Now().Add(-time.Hour))
	runtime := fakeRuntime{
		feeds: []FeedRuntime{{Config: &feed.Config{ID: "show", URL: "https://rumble.com/c/Example", Format: model.FormatAudio}}},
		session: RumbleSession{CookiesFile: cookies, LastCheck: &RumbleSessionCheck{
			CheckedAt: time.Now().UTC(), FeedID: "show", PremiumAccess: false,
		}},
	}
	srv, database := newTestServer(t, proxyConfig(), runtime)
	require.NoError(t, database.AddFeed(t.Context(), "show", &model.Feed{ID: "show", Episodes: []*model.Episode{
		{ID: "1", Status: model.EpisodePublished},
		{ID: "2", Status: model.EpisodeNew, ReasonCode: model.ReasonEntitlementRequired},
		{ID: "3", Status: model.EpisodeNew, ReasonCode: model.ReasonEntitlementRequired},
		{ID: "4", Status: model.EpisodeError, ReasonCode: model.ReasonEntitlementRequired},
	}}))

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "alice")
	rec := serve(srv, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "secret-session-value")

	var status Status
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &status))
	require.NotNil(t, status.Rumble)
	assert.Equal(t, RumbleSessionNoPremium, status.Rumble.State)
	require.Len(t, status.Feeds, 1)
	assert.Equal(t, 3, status.Feeds[0].PremiumSkipped, "an earlier error does not hide a later entitlement skip")
}

func TestStatusEndpointOmitsRumbleWithoutRumble(t *testing.T) {
	srv, _ := newTestServer(t, proxyConfig(), fakeRuntime{feeds: []FeedRuntime{{Config: &feed.Config{ID: "yt", URL: "https://youtube.com/channel/abc"}}}})
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.RemoteAddr = "10.0.0.2:1"
	req.Header.Set("Remote-User", "alice")
	rec := serve(srv, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), `"rumble"`)
}
