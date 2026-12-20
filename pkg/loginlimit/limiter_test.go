package loginlimit

import (
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter() (*Limiter, *clock) {
	c := &clock{t: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)}
	l := New(Default)
	l.now = c.now
	return l, c
}

func TestFiveFailuresLockTheAccountForFifteenMinutes(t *testing.T) {
	l, c := newTestLimiter()
	for i := 0; i < 4; i++ {
		require.NoError(t, l.Allow("admin", "192.0.2.1"))
		l.RecordFailure("admin")
	}
	require.NoError(t, l.Allow("admin", "192.0.2.1"), "four failures do not lock")
	l.RecordFailure("admin")

	assert.Equal(t, ErrAccountLocked, l.Allow("admin", "192.0.2.1"))
	assert.Equal(t, ErrAccountLocked, l.Allow("admin", "198.51.100.9"), "a locked account is locked from every address")
	assert.NoError(t, l.Allow("other", "192.0.2.1"), "other accounts are unaffected")

	c.advance(14 * time.Minute)
	assert.Equal(t, ErrAccountLocked, l.Allow("admin", "192.0.2.1"))
	c.advance(time.Minute + time.Second)
	assert.NoError(t, l.Allow("admin", "192.0.2.1"), "the lockout clears after 15 minutes")
}

func TestFailuresOutsideTheWindowDoNotCount(t *testing.T) {
	l, c := newTestLimiter()
	for i := 0; i < 4; i++ {
		l.RecordFailure("admin")
	}
	c.advance(16 * time.Minute)
	l.RecordFailure("admin")
	assert.NoError(t, l.Allow("admin", "192.0.2.1"), "the earlier four expired")
}

func TestSuccessClearsFailures(t *testing.T) {
	l, _ := newTestLimiter()
	for i := 0; i < 4; i++ {
		l.RecordFailure("admin")
	}
	l.RecordSuccess("admin")
	l.RecordFailure("admin")
	assert.NoError(t, l.Allow("admin", "192.0.2.1"))
}

func TestTwentyAttemptsPerAddress(t *testing.T) {
	l, c := newTestLimiter()
	for i := 0; i < 20; i++ {
		require.NoError(t, l.Allow("admin", "192.0.2.1"), "attempt %d", i+1)
		l.RecordAttempt("192.0.2.1")
	}
	assert.Equal(t, ErrAddressLimited, l.Allow("admin", "192.0.2.1"), "the 21st attempt is refused")
	assert.NoError(t, l.Allow("admin", "198.51.100.9"), "other addresses are unaffected")

	c.advance(15*time.Minute + time.Second)
	assert.NoError(t, l.Allow("admin", "192.0.2.1"), "the window moves on")
}

func mustNets(t *testing.T, cidrs ...string) []*net.IPNet {
	t.Helper()
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		require.NoError(t, err)
		out = append(out, n)
	}
	return out
}

func TestClientAddressTrustsForwardedOnlyFromTrustedProxies(t *testing.T) {
	trusted := mustNets(t, "10.0.0.0/8")

	direct := httptest.NewRequest("GET", "/", nil)
	direct.RemoteAddr = "203.0.113.5:4000"
	direct.Header.Set("X-Forwarded-For", "1.2.3.4")
	assert.Equal(t, "203.0.113.5", ClientAddress(direct, trusted).String(), "an untrusted peer cannot claim another address")

	proxied := httptest.NewRequest("GET", "/", nil)
	proxied.RemoteAddr = "10.0.0.2:4000"
	proxied.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.7")
	assert.Equal(t, "198.51.100.7", ClientAddress(proxied, trusted).String(), "the rightmost untrusted hop is the client")

	chained := httptest.NewRequest("GET", "/", nil)
	chained.RemoteAddr = "10.0.0.2:4000"
	chained.Header.Set("X-Forwarded-For", "198.51.100.7, 10.0.0.9")
	assert.Equal(t, "198.51.100.7", ClientAddress(chained, trusted).String(), "trusted hops are skipped")

	spoofed := httptest.NewRequest("GET", "/", nil)
	spoofed.RemoteAddr = "10.0.0.2:4000"
	spoofed.Header.Set("X-Forwarded-For", "not-an-ip")
	assert.Equal(t, "10.0.0.2", ClientAddress(spoofed, trusted).String(), "a malformed entry is not believed")

	noHeader := httptest.NewRequest("GET", "/", nil)
	noHeader.RemoteAddr = "10.0.0.2:4000"
	assert.Equal(t, "10.0.0.2", ClientAddress(noHeader, trusted).String())

	assert.Equal(t, "203.0.113.5", ClientAddress(direct, nil).String(), "no trusted proxies, no forwarded header")
}
