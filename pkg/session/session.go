// Package session holds signed-in sessions, as decided in docs/wayfinder/tickets/0009-launch-auth.md
// and 0015-phase-4-decisions.md:
//
//   - Cookies are Secure, HttpOnly, and SameSite=Strict, with a __Host- name per audience.
//   - A session ends after 30 minutes without use, or 12 hours after sign-in, whichever is first.
//   - Each session belongs to one audience, admin or listener. The other server refuses it.
//   - Signing out deletes the session on the server, not just the cookie.
//
// The cookie holds a random token. The store keeps only its SHA-256 hash, so a copy of the store
// cannot be used to sign in.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/authz"
)

// Audience is the server a session belongs to.
type Audience string

const (
	AudienceAdmin    Audience = "admin"
	AudienceListener Audience = "listener"
)

const (
	// IdleTimeout ends a session that has not been used for this long.
	IdleTimeout = 30 * time.Minute
	// AbsoluteTimeout ends a session this long after sign-in, however active it is.
	AbsoluteTimeout = 12 * time.Hour
	// touchInterval limits how often a session's last use is written, to spare the store.
	touchInterval = time.Minute
)

// Record is a stored session.
type Record struct {
	User       string
	Role       authz.Role
	Audience   Audience
	Method     authz.Method // how the user signed in: authz.MethodPassword or authz.MethodOIDC
	CreatedAt  time.Time
	LastSeenAt time.Time
}

// Store keeps sessions by token hash.
type Store interface {
	CreateSession(ctx context.Context, tokenHash string, record Record) error
	Session(ctx context.Context, tokenHash string) (Record, bool, error)
	TouchSession(ctx context.Context, tokenHash string, at time.Time) error
	DeleteSession(ctx context.Context, tokenHash string) error
}

// Manager issues and checks sessions for one audience.
type Manager struct {
	store    Store
	audience Audience
	now      func() time.Time
}

// NewManager returns a manager for audience.
func NewManager(store Store, audience Audience) *Manager {
	return &Manager{store: store, audience: audience, now: time.Now}
}

// CookieName is the session cookie for this manager's audience. The __Host- prefix makes browsers
// require Secure and Path=/ and refuse a Domain, so the cookie stays on this host.
func (m *Manager) CookieName() string {
	return "__Host-podsync-" + string(m.audience)
}

// Start signs user in with role: it stores a new session, remembering how they signed in, and sets
// its cookie.
func (m *Manager) Start(ctx context.Context, w http.ResponseWriter, user string, role authz.Role, method authz.Method) error {
	token, err := newToken()
	if err != nil {
		return err
	}
	now := m.now().UTC()
	record := Record{User: user, Role: role, Audience: m.audience, Method: method, CreatedAt: now, LastSeenAt: now}
	if err := m.store.CreateSession(ctx, hashToken(token), record); err != nil {
		return errors.Wrap(err, "store session")
	}
	http.SetCookie(w, m.cookie(token, int(AbsoluteTimeout.Seconds())))
	return nil
}

// Principal returns who the request is signed in as. A request with no session, an unknown or
// tampered token, a session for the other audience, or an expired session is anonymous. An expired
// session is deleted. Anonymous callers cannot write: authz.Authorize refuses them with 401.
func (m *Manager) Principal(ctx context.Context, r *http.Request) (authz.Principal, error) {
	record, found, err := m.Current(ctx, r)
	if err != nil || !found {
		return authz.Anonymous, err
	}
	return authz.Principal{User: record.User, Role: record.Role, Authenticated: true, Method: record.Method}, nil
}

// Current returns the request's live session, and whether there is one, under the same rules as
// Principal.
func (m *Manager) Current(ctx context.Context, r *http.Request) (Record, bool, error) {
	cookie, err := r.Cookie(m.CookieName())
	if err != nil || cookie.Value == "" {
		return Record{}, false, nil
	}
	hash := hashToken(cookie.Value)
	record, found, err := m.store.Session(ctx, hash)
	if err != nil {
		return Record{}, false, errors.Wrap(err, "read session")
	}
	if !found || record.Audience != m.audience {
		return Record{}, false, nil
	}
	now := m.now().UTC()
	if now.Sub(record.LastSeenAt) >= IdleTimeout || now.Sub(record.CreatedAt) >= AbsoluteTimeout {
		if err := m.store.DeleteSession(ctx, hash); err != nil {
			return Record{}, false, errors.Wrap(err, "delete expired session")
		}
		return Record{}, false, nil
	}
	if now.Sub(record.LastSeenAt) >= touchInterval {
		if err := m.store.TouchSession(ctx, hash, now); err != nil {
			return Record{}, false, errors.Wrap(err, "record session use")
		}
		record.LastSeenAt = now
	}
	return record, true, nil
}

// ExpiresAt is when the session ends however active it is.
func (r Record) ExpiresAt() time.Time { return r.CreatedAt.Add(AbsoluteTimeout) }

// End signs the request out: it deletes the stored session and clears the cookie.
func (m *Manager) End(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	if cookie, err := r.Cookie(m.CookieName()); err == nil && cookie.Value != "" {
		if err := m.store.DeleteSession(ctx, hashToken(cookie.Value)); err != nil {
			return errors.Wrap(err, "delete session")
		}
	}
	http.SetCookie(w, m.cookie("", -1))
	return nil
}

func (m *Manager) cookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     m.CookieName(),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	}
}

func newToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errors.Wrap(err, "generate session token")
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
