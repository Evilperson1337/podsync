package netpolicy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProbeRequiresOriginAndPrivateAddressPermission(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		assert.Empty(t, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte("feed"))
	}))
	defer server.Close()
	client, err := NewProbeClient(server.URL, Config{})
	require.NoError(t, err)
	_, err = client.Probe(t.Context(), server.URL)
	require.ErrorIs(t, err, ErrDenied)
	assert.Zero(t, hits)
	client, err = NewProbeClient(server.URL, Config{PrivateCIDRs: []string{"127.0.0.1/32"}})
	require.NoError(t, err)
	result, err := client.Probe(t.Context(), server.URL)
	require.NoError(t, err)
	assert.Equal(t, 200, result.Status)
	assert.Len(t, result.SHA256, 64)
	_, err = client.Probe(t.Context(), "http://example.invalid/")
	require.ErrorIs(t, err, ErrDenied, "a private exception does not allow arbitrary origins")
	_, err = client.Probe(t.Context(), "http://user:password@"+server.Listener.Addr().String())
	require.ErrorIs(t, err, ErrDenied)
}

func TestProbeRechecksDNSAtEveryConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer server.Close()
	client, err := NewProbeClient("http://public.test", Config{})
	require.NoError(t, err)
	lookups, dials := 0, 0
	client.lookup = func(context.Context, string) ([]net.IPAddr, error) {
		lookups++
		ip := "203.0.113.1"
		if lookups > 1 {
			ip = "127.0.0.1"
		}
		return []net.IPAddr{{IP: net.ParseIP(ip)}}, nil
	}
	client.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		dials++
		assert.Equal(t, "203.0.113.1:80", address)
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	_, err = client.Probe(t.Context(), "http://public.test/feed.xml")
	require.NoError(t, err)
	_, err = client.Probe(t.Context(), "http://public.test/feed.xml")
	require.ErrorIs(t, err, ErrDenied)
	assert.Equal(t, 1, dials, "the rebound private address never reaches the dialer")
}

func TestProbeRedirectsCannotEscapeOriginOrIPPolicy(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		t.Run(map[bool]string{false: "origin", true: "private_ip"}[allowed], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://other.test/secret", http.StatusFound)
			}))
			defer server.Close()
			config := Config{}
			if allowed {
				config.AllowedOrigins = []string{"http://other.test"}
			}
			client, err := NewProbeClient("http://public.test", config)
			require.NoError(t, err)
			client.lookup = func(_ context.Context, host string) ([]net.IPAddr, error) {
				ip := "203.0.113.1"
				if host == "other.test" {
					ip = "10.0.0.1"
				}
				return []net.IPAddr{{IP: net.ParseIP(ip)}}, nil
			}
			dials := 0
			client.dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
				dials++
				return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
			}
			_, err = client.Probe(t.Context(), "http://public.test/feed.xml")
			require.ErrorIs(t, err, ErrDenied)
			assert.Equal(t, 1, dials)
		})
	}
}

func TestProbeBlocksSpecialAddresses(t *testing.T) {
	client, err := NewProbeClient("https://example.test", Config{})
	require.NoError(t, err)
	for _, text := range []string{"10.0.0.1", "192.168.1.1", "127.0.0.1", "169.254.169.254", "::1", "::ffff:127.0.0.1", "fd00::1", "fe80::1", "0.0.0.0", "224.0.0.1", "100.100.100.200"} {
		assert.False(t, client.allowedIP(net.ParseIP(text)), text)
	}
	for _, config := range []Config{{AllowedOrigins: []string{"http://example.test/path"}}, {AllowedOrigins: []string{"ftp://example.test"}}, {PrivateCIDRs: []string{"bad"}}} {
		require.Error(t, config.Validate())
	}
}

func TestWebhookPostChecksEveryAttemptAndNeverRedirects(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "stable-event", r.Header.Get("X-Podsync-Event-ID"))
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/secret", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client, err := NewProbeClient(server.URL, Config{})
	require.NoError(t, err)
	_, err = client.PostWebhook(t.Context(), server.URL, "stable-event", []byte(`{}`))
	require.ErrorIs(t, err, ErrDenied)
	assert.Zero(t, hits)
	client, err = NewProbeClient(server.URL, Config{PrivateCIDRs: []string{"127.0.0.1/32"}})
	require.NoError(t, err)
	status, err := client.PostWebhook(t.Context(), server.URL+"/redirect", "stable-event", []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusFound, status)
	assert.Equal(t, 1, hits, "redirect target is never requested")
	status, err = client.PostWebhook(t.Context(), server.URL, "stable-event", []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusNoContent, status)
	assert.Equal(t, 2, hits)
}
