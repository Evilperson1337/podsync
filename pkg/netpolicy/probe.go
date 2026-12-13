// Package netpolicy checks outbound destinations before requests and at connection time.
package netpolicy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Config is deployment-owned; origins and private CIDRs must both allow an internal destination.
type Config struct {
	AllowedOrigins []string `toml:"allowed_origins" doc:"Additional HTTP or HTTPS origins permitted for outbound probes, including explicit ports. No paths or credentials."`
	PrivateCIDRs   []string `toml:"private_cidrs" doc:"Explicit private, loopback or link-local CIDRs outbound probes may reach. The destination origin must also be allowed."`
}

var ErrDenied = errors.New("outbound destination is not allowed")

// Validate checks deployment policy without resolving or contacting any host.
func (c Config) Validate() error {
	for _, text := range c.AllowedOrigins {
		u, err := url.Parse(text)
		if err != nil {
			return fmt.Errorf("invalid allowed origin")
		}
		if _, err := origin(u); err != nil {
			return err
		}
		if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("allowed origins cannot contain paths, queries or fragments")
		}
	}
	for _, text := range c.PrivateCIDRs {
		if _, _, err := net.ParseCIDR(text); err != nil {
			return fmt.Errorf("invalid outbound private CIDR: %w", err)
		}
	}
	return nil
}

// ProbeClient uses no proxy or cookie jar. Every redirect and every resolved address is checked.
type ProbeClient struct {
	client  *http.Client
	origins map[string]bool
	private []*net.IPNet
	lookup  func(context.Context, string) ([]net.IPAddr, error)
	dial    func(context.Context, string, string) (net.Conn, error)
}

func origin(u *url.URL) (string, error) {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.Contains(u.Hostname(), "%") || strings.HasSuffix(u.Hostname(), ".") {
		return "", ErrDenied
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", ErrDenied
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), strconv.Itoa(n)), nil
}

// NewProbeClient adds the configured public hostname's origin to the deployment list.
func NewProbeClient(hostname string, config Config) (*ProbeClient, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	u, err := url.Parse(hostname)
	if err != nil {
		return nil, err
	}
	primary, err := origin(u)
	if err != nil {
		return nil, err
	}
	p := &ProbeClient{origins: map[string]bool{primary: true}, lookup: net.DefaultResolver.LookupIPAddr, dial: (&net.Dialer{Timeout: 5 * time.Second}).DialContext}
	for _, text := range config.AllowedOrigins {
		parsed, _ := url.Parse(text)
		key, _ := origin(parsed)
		p.origins[key] = true
	}
	for _, text := range config.PrivateCIDRs {
		_, network, _ := net.ParseCIDR(text)
		p.private = append(p.private, network)
	}
	transport := &http.Transport{DialContext: p.dialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 5 * time.Second, MaxResponseHeaderBytes: 64 << 10, DisableKeepAlives: true}
	p.client = &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Referer")
		if len(via) > 3 {
			return fmt.Errorf("too many probe redirects")
		}
		return p.checkURL(req.URL)
	}}
	return p, nil
}

func (p *ProbeClient) checkURL(u *url.URL) error {
	key, err := origin(u)
	if err != nil || !p.origins[key] {
		return ErrDenied
	}
	return nil
}

func (p *ProbeClient) allowedIP(ip net.IP) bool {
	for _, network := range p.private {
		if network.Contains(ip) {
			return true
		}
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	_, shared, _ := net.ParseCIDR("100.64.0.0/10")
	return !shared.Contains(ip)
}

func (p *ProbeClient) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := p.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("probe host has no addresses")
	}
	for _, ip := range ips {
		if !p.allowedIP(ip.IP) {
			return nil, ErrDenied
		}
	}
	var last error
	for _, ip := range ips {
		conn, err := p.dial(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

// ProbeResult contains response facts, never response bodies or authentication material.
type ProbeResult struct {
	Status      int    `json:"status"`
	ContentType string `json:"content_type"`
	Bytes       int    `json:"bytes"`
	Truncated   bool   `json:"truncated"`
	SHA256      string `json:"sha256,omitempty"`
}

// Probe performs a bounded GET. A hash is returned only when the whole response fits the limit.
func (p *ProbeClient) Probe(ctx context.Context, target string) (ProbeResult, error) {
	u, err := url.Parse(target)
	if err != nil {
		return ProbeResult{}, ErrDenied
	}
	if err = p.checkURL(u); err != nil {
		return ProbeResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return ProbeResult{}, err
	}
	req.Header.Set("User-Agent", "Podsync-Publication-Probe")
	response, err := p.client.Do(req)
	if err != nil {
		return ProbeResult{}, err
	}
	defer response.Body.Close()
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return ProbeResult{}, err
	}
	result := ProbeResult{Status: response.StatusCode, ContentType: response.Header.Get("Content-Type"), Bytes: len(body), Truncated: len(body) > limit}
	if result.Truncated {
		result.Bytes = limit
	} else {
		hash := sha256.Sum256(body)
		result.SHA256 = hex.EncodeToString(hash[:])
	}
	return result, nil
}

// PostWebhook sends a bounded JSON payload through the same origin and connect-time IP policy as
// publication probes. Redirects are refused so a 301/302/303 cannot turn the POST into a GET.
func (p *ProbeClient) PostWebhook(ctx context.Context, target string, eventID string, body []byte) (int, error) {
	if len(body) > 64<<10 {
		return 0, fmt.Errorf("webhook payload is too large")
	}
	u, err := url.Parse(target)
	if err != nil || p.checkURL(u) != nil {
		return 0, ErrDenied
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return 0, ErrDenied
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Podsync-Webhook")
	req.Header.Set("X-Podsync-Event-ID", eventID)
	client := *p.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1024))
	return response.StatusCode, nil
}
