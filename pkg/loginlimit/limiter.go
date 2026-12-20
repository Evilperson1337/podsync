// Package loginlimit limits local sign-in, as decided in
// docs/wayfinder/tickets/0014-phase-3-details.md: 5 failed sign-ins on an account within 15 minutes
// lock it for 15 minutes, and one source address may make 20 attempts within 15 minutes. Counters
// live in memory and reset when Podsync restarts. The recovery administrator follows the same
// limits, so its lockout always clears within 15 minutes.
package loginlimit

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Policy is a set of limits.
type Policy struct {
	AccountFailures int           // failures that lock an account
	AccountWindow   time.Duration // window the failures are counted over
	Lockout         time.Duration // how long a locked account stays locked
	AddressAttempts int           // attempts allowed from one address
	AddressWindow   time.Duration // window the attempts are counted over
}

// Default is the policy decided in 0014.
var Default = Policy{
	AccountFailures: 5,
	AccountWindow:   15 * time.Minute,
	Lockout:         15 * time.Minute,
	AddressAttempts: 20,
	AddressWindow:   15 * time.Minute,
}

var (
	// ErrAccountLocked means the account had too many failed sign-ins. It is refused from every address.
	ErrAccountLocked = errors.New("too many failed sign-ins for this account; try again later")
	// ErrAddressLimited means this address made too many attempts.
	ErrAddressLimited = errors.New("too many sign-in attempts from this address; try again later")
)

// Limiter tracks sign-in attempts. It is safe for concurrent use.
type Limiter struct {
	mu       sync.Mutex
	policy   Policy
	now      func() time.Time
	failures map[string][]time.Time
	locked   map[string]time.Time
	attempts map[string][]time.Time
}

// New returns a limiter with the given policy.
func New(policy Policy) *Limiter {
	return &Limiter{
		policy:   policy,
		now:      time.Now,
		failures: map[string][]time.Time{},
		locked:   map[string]time.Time{},
		attempts: map[string][]time.Time{},
	}
}

// Allow reports whether a sign-in for account from address may be checked. It records nothing.
func (l *Limiter) Allow(account, address string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(recent(l.attempts, address, now.Add(-l.policy.AddressWindow))) >= l.policy.AddressAttempts {
		return ErrAddressLimited
	}
	if until, ok := l.locked[account]; ok {
		if now.Before(until) {
			return ErrAccountLocked
		}
		delete(l.locked, account)
	}
	return nil
}

// RecordAttempt counts one attempt from address.
func (l *Limiter) RecordAttempt(address string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.attempts[address] = append(recent(l.attempts, address, now.Add(-l.policy.AddressWindow)), now)
}

// RecordFailure counts a failed password check for account. Reaching the limit locks the account.
func (l *Limiter) RecordFailure(account string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	failures := append(recent(l.failures, account, now.Add(-l.policy.AccountWindow)), now)
	if len(failures) >= l.policy.AccountFailures {
		l.locked[account] = now.Add(l.policy.Lockout)
		delete(l.failures, account)
		return
	}
	l.failures[account] = failures
}

// RecordSuccess clears the account's failures.
func (l *Limiter) RecordSuccess(account string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, account)
}

// recent drops entries older than cutoff and returns what is left.
func recent(m map[string][]time.Time, key string, cutoff time.Time) []time.Time {
	kept := m[key][:0]
	for _, at := range m[key] {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		delete(m, key)
		return nil
	}
	m[key] = kept
	return kept
}

// ClientAddress returns the address a request came from. The connecting address is used, unless
// it is a trusted proxy: then the rightmost X-Forwarded-For entry that is not a trusted proxy is
// used. Clients can write X-Forwarded-For themselves, so it is never read from anyone else.
func ClientAddress(r *http.Request, trusted []*net.IPNet) net.IP {
	peer := peerIP(r.RemoteAddr)
	if peer == nil || !contains(trusted, peer) {
		return peer
	}
	var hops []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(header, ",")...)
	}
	client := peer
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(hops[i]))
		if ip == nil {
			// A malformed entry ends the chain. Use the last address that was trustworthy to read.
			return client
		}
		client = ip
		if !contains(trusted, ip) {
			return ip
		}
	}
	return client
}

func peerIP(remoteAddr string) net.IP {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	return net.ParseIP(host)
}

func contains(networks []*net.IPNet, ip net.IP) bool {
	for _, network := range networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}
