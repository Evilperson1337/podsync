package oidcauth

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/oidcauth/oidctest"
)

var ada = oidctest.User{Subject: "sub-ada", Username: "ada", Groups: []string{"podsync-admins", "staff"}}

func newTestClient(p *oidctest.Provider) *Client {
	return New(Config{
		IssuerURL:    p.Issuer(),
		ClientID:     p.ClientID,
		ClientSecret: p.ClientSecret,
		RedirectURL:  "https://admin.example.test/api/v1/oidc/callback",
		HTTPClient:   p.Server.Client(),
	})
}

// signIn runs a whole sign-in and returns its result.
func signIn(t *testing.T, c *Client, p *oidctest.Provider, user oidctest.User) (Identity, error) {
	t.Helper()
	ctx := context.Background()
	flow, err := NewFlow()
	require.NoError(t, err)
	authURL, err := c.AuthCodeURL(ctx, flow)
	require.NoError(t, err)
	callback, err := url.Parse(p.SignIn(t, authURL, user))
	require.NoError(t, err)
	return c.Finish(ctx, flow, callback.Query().Get("state"), callback.Query().Get("code"))
}

func TestSignInWithAValidToken(t *testing.T) {
	p := oidctest.New(t)
	identity, err := signIn(t, newTestClient(p), p, ada)
	require.NoError(t, err)
	assert.Equal(t, Identity{Subject: "sub-ada", Username: "ada", Groups: []string{"podsync-admins", "staff"}}, identity)
}

func TestEveryWrongTokenIsRejected(t *testing.T) {
	// Each case breaks one thing, and must be refused for that reason.
	cases := map[string]struct {
		breakIt func(*oidctest.Provider)
		reason  string
	}{
		"wrong issuer":    {func(p *oidctest.Provider) { p.WrongIssuer = true }, "issued by a different provider"},
		"wrong audience":  {func(p *oidctest.Provider) { p.WrongAudience = true }, "audience"},
		"wrong signature": {func(p *oidctest.Provider) { p.WrongKey = true }, "signature"},
		"wrong nonce":     {func(p *oidctest.Provider) { p.WrongNonce = true }, "nonce"},
		"expired":         {func(p *oidctest.Provider) { p.Expired = true }, "expired"},
		"no ID token":     {func(p *oidctest.Provider) { p.OmitIDToken = true }, "no ID token"},
	}
	for name, c := range cases {
		p := oidctest.New(t)
		c.breakIt(p)
		_, err := signIn(t, newTestClient(p), p, ada)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), c.reason, name)
	}
}

func TestNonceAndMissingTokenHaveTheirOwnErrors(t *testing.T) {
	p := oidctest.New(t)
	p.WrongNonce = true
	_, err := signIn(t, newTestClient(p), p, ada)
	assert.True(t, errors.Is(err, ErrNonceMismatch), "got %v", err)

	p = oidctest.New(t)
	p.OmitIDToken = true
	_, err = signIn(t, newTestClient(p), p, ada)
	assert.True(t, errors.Is(err, ErrNoIDToken), "got %v", err)
}

func TestWrongStateIsRejectedBeforeAnyExchange(t *testing.T) {
	p := oidctest.New(t)
	c := newTestClient(p)
	ctx := context.Background()
	flow, err := NewFlow()
	require.NoError(t, err)
	authURL, err := c.AuthCodeURL(ctx, flow)
	require.NoError(t, err)
	callback, err := url.Parse(p.SignIn(t, authURL, ada))
	require.NoError(t, err)

	_, err = c.Finish(ctx, flow, "forged-state", callback.Query().Get("code"))
	assert.True(t, errors.Is(err, ErrStateMismatch))

	// The code was not spent by the refused attempt, so the right state still works.
	_, err = c.Finish(ctx, flow, callback.Query().Get("state"), callback.Query().Get("code"))
	assert.NoError(t, err)
}

func TestTheCodeOnlyWorksWithThisFlowsVerifier(t *testing.T) {
	p := oidctest.New(t)
	c := newTestClient(p)
	ctx := context.Background()
	flow, err := NewFlow()
	require.NoError(t, err)
	authURL, err := c.AuthCodeURL(ctx, flow)
	require.NoError(t, err)
	callback, err := url.Parse(p.SignIn(t, authURL, ada))
	require.NoError(t, err)

	stolen := flow
	other, err := NewFlow()
	require.NoError(t, err)
	stolen.Verifier = other.Verifier
	_, err = c.Finish(ctx, stolen, callback.Query().Get("state"), callback.Query().Get("code"))
	assert.Error(t, err, "PKCE stops a stolen code from being used without the verifier")
}

func TestUsernameFallsBackToSubject(t *testing.T) {
	p := oidctest.New(t)
	identity, err := signIn(t, newTestClient(p), p, oidctest.User{Subject: "sub-only"})
	require.NoError(t, err)
	assert.Equal(t, "sub-only", identity.Username)
	assert.Empty(t, identity.Groups)
}

func TestProviderDownDoesNotBreakStartupButFailsSignIn(t *testing.T) {
	p := oidctest.New(t)
	c := newTestClient(p) // New does not contact the provider.
	p.Server.Close()
	flow, err := NewFlow()
	require.NoError(t, err)
	_, err = c.AuthCodeURL(context.Background(), flow)
	assert.Error(t, err, "sign-in reports the provider as unreachable")
}
