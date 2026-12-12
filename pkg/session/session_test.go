package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
)

type memoryStore struct {
	sessions map[string]Record
	touches  int
}

func newMemoryStore() *memoryStore { return &memoryStore{sessions: map[string]Record{}} }

func (s *memoryStore) CreateSession(_ context.Context, hash string, r Record) error {
	s.sessions[hash] = r
	return nil
}

func (s *memoryStore) Session(_ context.Context, hash string) (Record, bool, error) {
	r, ok := s.sessions[hash]
	return r, ok, nil
}

func (s *memoryStore) TouchSession(_ context.Context, hash string, at time.Time) error {
	r := s.sessions[hash]
	r.LastSeenAt = at
	s.sessions[hash] = r
	s.touches++
	return nil
}

func (s *memoryStore) DeleteSession(_ context.Context, hash string) error {
	delete(s.sessions, hash)
	return nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestManager(store Store, audience Audience) (*Manager, *clock) {
	c := &clock{t: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)}
	m := NewManager(store, audience)
	m.now = c.now
	return m, c
}

// signIn starts a session and returns the cookie a browser would send back.
func signIn(t *testing.T, m *Manager, role authz.Role) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	require.NoError(t, m.Start(context.Background(), rec, "ada", role, authz.MethodPassword))
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	return cookies[0]
}

func requestWith(cookie *http.Cookie) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	return r
}

func TestStartSetsAStrictSecureCookie(t *testing.T) {
	m, _ := newTestManager(newMemoryStore(), AudienceAdmin)
	cookie := signIn(t, m, authz.RoleAdministrator)

	assert.Equal(t, "__Host-podsync-admin", cookie.Name)
	assert.True(t, cookie.Secure)
	assert.True(t, cookie.HttpOnly)
	assert.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	assert.Equal(t, "/", cookie.Path)
	assert.Empty(t, cookie.Domain)
	assert.Equal(t, int(AbsoluteTimeout.Seconds()), cookie.MaxAge)
	assert.Len(t, cookie.Value, 43, "32 random bytes, base64url without padding")
}

func TestStoreKeepsOnlyTheTokenHash(t *testing.T) {
	store := newMemoryStore()
	m, _ := newTestManager(store, AudienceAdmin)
	cookie := signIn(t, m, authz.RoleAdministrator)

	require.Len(t, store.sessions, 1)
	for hash := range store.sessions {
		assert.NotEqual(t, cookie.Value, hash)
		assert.Equal(t, hashToken(cookie.Value), hash)
	}
}

func TestValidSessionIsThePrincipal(t *testing.T) {
	m, _ := newTestManager(newMemoryStore(), AudienceListener)
	cookie := signIn(t, m, authz.RoleListener)

	p, err := m.Principal(context.Background(), requestWith(cookie))
	require.NoError(t, err)
	assert.Equal(t, authz.Principal{User: "ada", Role: authz.RoleListener, Authenticated: true, Method: authz.MethodPassword}, p)
}

func TestCurrentGivesTheSessionTimes(t *testing.T) {
	m, c := newTestManager(newMemoryStore(), AudienceAdmin)
	started := c.t
	cookie := signIn(t, m, authz.RoleAdministrator)
	c.t = c.t.Add(5 * time.Minute)

	record, found, err := m.Current(context.Background(), requestWith(cookie))
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, authz.MethodPassword, record.Method)
	assert.Equal(t, started, record.CreatedAt)
	assert.Equal(t, c.t, record.LastSeenAt, "a use after the touch interval is recorded")
	assert.Equal(t, started.Add(AbsoluteTimeout), record.ExpiresAt())

	_, found, err = m.Current(context.Background(), requestWith(&http.Cookie{Name: m.CookieName(), Value: "forged"}))
	require.NoError(t, err)
	assert.False(t, found)
}

func TestIdleSessionExpiresAndCannotWrite(t *testing.T) {
	store := newMemoryStore()
	m, c := newTestManager(store, AudienceAdmin)
	cookie := signIn(t, m, authz.RoleAdministrator)

	c.t = c.t.Add(29 * time.Minute)
	p, err := m.Principal(context.Background(), requestWith(cookie))
	require.NoError(t, err)
	require.True(t, p.Authenticated, "29 minutes idle is still signed in")

	c.t = c.t.Add(30 * time.Minute)
	p, err = m.Principal(context.Background(), requestWith(cookie))
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, p, "30 minutes since the last use ends the session")
	assert.Empty(t, store.sessions, "an expired session is deleted")
	assert.Equal(t, authz.ErrUnauthenticated, authz.Authorize(p, authz.ActionAdminister), "an expired session cannot write")
}

func TestActiveSessionStillEndsAfterTwelveHours(t *testing.T) {
	m, c := newTestManager(newMemoryStore(), AudienceAdmin)
	cookie := signIn(t, m, authz.RoleAdministrator)

	// Use it every 20 minutes, so it never goes idle.
	for elapsed := time.Duration(0); elapsed < AbsoluteTimeout-20*time.Minute; elapsed += 20 * time.Minute {
		c.t = c.t.Add(20 * time.Minute)
		p, err := m.Principal(context.Background(), requestWith(cookie))
		require.NoError(t, err)
		require.True(t, p.Authenticated, "still signed in after %s", elapsed+20*time.Minute)
	}
	c.t = c.t.Add(20 * time.Minute)
	p, err := m.Principal(context.Background(), requestWith(cookie))
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, p, "12 hours after sign-in the session ends however active it is")
}

func TestUseIsRecordedAtMostOncePerMinute(t *testing.T) {
	store := newMemoryStore()
	m, c := newTestManager(store, AudienceAdmin)
	cookie := signIn(t, m, authz.RoleAdministrator)

	for i := 0; i < 5; i++ {
		c.t = c.t.Add(10 * time.Second)
		_, err := m.Principal(context.Background(), requestWith(cookie))
		require.NoError(t, err)
	}
	assert.Equal(t, 0, store.touches, "uses within a minute of the last write are not written")

	c.t = c.t.Add(time.Minute)
	_, err := m.Principal(context.Background(), requestWith(cookie))
	require.NoError(t, err)
	assert.Equal(t, 1, store.touches)
}

func TestSessionForTheOtherAudienceIsRefused(t *testing.T) {
	store := newMemoryStore()
	admin, _ := newTestManager(store, AudienceAdmin)
	listener, _ := newTestManager(store, AudienceListener)
	cookie := signIn(t, admin, authz.RoleAdministrator)

	// Cookies are scoped by host, not port, so the listener server can receive the admin cookie.
	// It looks for its own cookie name, and even under that name it refuses an admin session.
	disguised := &http.Cookie{Name: listener.CookieName(), Value: cookie.Value}
	p, err := listener.Principal(context.Background(), requestWith(disguised))
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, p)
	assert.Len(t, store.sessions, 1, "the admin session itself is untouched")
}

func TestUnknownOrMissingTokenIsAnonymous(t *testing.T) {
	m, _ := newTestManager(newMemoryStore(), AudienceAdmin)

	p, err := m.Principal(context.Background(), requestWith(nil))
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, p)

	p, err = m.Principal(context.Background(), requestWith(&http.Cookie{Name: m.CookieName(), Value: "forged-token"}))
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, p)
}

func TestEndDeletesTheSessionOnTheServer(t *testing.T) {
	store := newMemoryStore()
	m, _ := newTestManager(store, AudienceAdmin)
	cookie := signIn(t, m, authz.RoleAdministrator)

	rec := httptest.NewRecorder()
	require.NoError(t, m.End(context.Background(), rec, requestWith(cookie)))
	assert.Empty(t, store.sessions, "signing out deletes the stored session")
	cleared := rec.Result().Cookies()
	require.Len(t, cleared, 1)
	assert.Less(t, cleared[0].MaxAge, 0, "and tells the browser to drop the cookie")

	// A copy of the old cookie no longer works.
	p, err := m.Principal(context.Background(), requestWith(cookie))
	require.NoError(t, err)
	assert.Equal(t, authz.Anonymous, p)
}
