package cookiefile

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sample = "# Netscape HTTP Cookie File\r\n" +
	"# This is a comment\n" +
	"\n" +
	".rumble.com\tTRUE\t/\tTRUE\t2000000000\tsession\tsecret-session\n" +
	"#HttpOnly_.rumble.com\tTRUE\t/\tTRUE\t0\tauth\tsecret-auth\n" +
	"rumble.com\tFALSE\t/account\tFALSE\t2000000000\thostonly\tsecret-host\n" +
	".notrumble.com\tTRUE\t/\tFALSE\t2000000000\tlookalike\tx\n" +
	".youtube.com\tTRUE\t/\tTRUE\t2000000000\tyt\tx\n" +
	".rumble.com\tTRUE\t/\tTRUE\t1000000000\told\tx\n"

func TestParse(t *testing.T) {
	entries, err := Parse(strings.NewReader(sample))
	require.NoError(t, err)
	require.Len(t, entries, 6)

	assert.Equal(t, Entry{Domain: ".rumble.com", IncludeSubdomains: true, Path: "/", Secure: true, Expires: time.Unix(2000000000, 0).UTC(), Name: "session", Value: "secret-session"}, entries[0])
	assert.True(t, entries[1].HTTPOnly, "#HttpOnly_ lines are cookies, not comments")
	assert.True(t, entries[1].Expires.IsZero(), "expiry 0 is a session cookie")
	assert.False(t, entries[2].IncludeSubdomains)
}

func TestParseErrorsDoNotLeakValues(t *testing.T) {
	_, err := Parse(strings.NewReader(".rumble.com\tTRUE\t/\tTRUE\tnot-a-number\tname\tsuper-secret-value\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "line 1")
	assert.NotContains(t, err.Error(), "super-secret-value")

	_, err = Parse(strings.NewReader("only\ttwo-fields-super-secret\n"))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "super-secret")
}

func TestLoadFileMissing(t *testing.T) {
	_, err := LoadFile(filepath.Join(t.TempDir(), "missing.txt"))
	assert.True(t, os.IsNotExist(err))
}

func TestSelect(t *testing.T) {
	entries, err := Parse(strings.NewReader(sample))
	require.NoError(t, err)

	selected, expired := Select(entries, time.Unix(1500000000, 0), "rumble.com")
	names := make([]string, 0, len(selected))
	for _, entry := range selected {
		names = append(names, entry.Name)
	}
	assert.Equal(t, []string{"session", "auth", "hostonly"}, names, "lookalike and unrelated domains are excluded")
	assert.Equal(t, 1, expired)
}

func TestNewJar(t *testing.T) {
	entries, err := Parse(strings.NewReader(sample))
	require.NoError(t, err)
	selected, _ := Select(entries, time.Unix(1500000000, 0), "rumble.com")
	jar, err := NewJar(selected)
	require.NoError(t, err)

	names := func(raw string) []string {
		u, err := url.Parse(raw)
		require.NoError(t, err)
		cookies := jar.Cookies(u)
		out := make([]string, 0, len(cookies))
		for _, cookie := range cookies {
			out = append(out, cookie.Name)
		}
		return out
	}

	assert.ElementsMatch(t, []string{"session", "auth"}, names("https://rumble.com/c/Example"))
	assert.ElementsMatch(t, []string{"session", "auth"}, names("https://www.rumble.com/"), "subdomain cookies apply to www")
	assert.ElementsMatch(t, []string{"session", "auth", "hostonly"}, names("https://rumble.com/account/settings"))
	assert.NotContains(t, names("https://www.rumble.com/account/x"), "hostonly", "host-only cookies do not apply to subdomains")
	assert.Empty(t, names("http://rumble.com/c/Example"), "secure cookies are not sent over plain http")
	assert.Empty(t, names("https://notrumble.com/"))
}
