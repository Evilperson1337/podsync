// Package oidcauth signs users in through any OpenID Connect provider, with Keycloak as the tested
// reference. Decisions: docs/wayfinder/tickets/0009-launch-auth.md, 0013-phase-3-access-control.md,
// and 0014-phase-3-details.md (go-oidc/v3 for verification, x/oauth2 for the flow).
//
// Every sign-in checks issuer, audience, signature, and expiry (through go-oidc), the nonce, and
// the state (in the caller). It uses the authorization code flow with PKCE.
//
// The provider is discovered when someone first signs in, not at startup, so Podsync starts and
// the recovery administrator can sign in even when the identity provider is down.
package oidcauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/pkg/errors"
	"golang.org/x/oauth2"
)

// Config describes one OIDC client.
type Config struct {
	IssuerURL    string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	// GroupsClaim is the ID token claim that lists the user's groups. Defaults to "groups".
	GroupsClaim string
	// HTTPClient is used for discovery, keys, and the token exchange. Defaults to http.DefaultClient.
	HTTPClient *http.Client
}

// Identity is who signed in, from a verified ID token.
type Identity struct {
	Subject  string
	Username string
	Groups   []string
}

var (
	// ErrNonceMismatch means the ID token was not issued for this sign-in.
	ErrNonceMismatch = errors.New("the ID token nonce does not match this sign-in")
	// ErrNoIDToken means the provider answered the code exchange without an ID token.
	ErrNoIDToken = errors.New("the identity provider returned no ID token")
	// ErrStateMismatch means the callback's state does not match the sign-in that started it.
	ErrStateMismatch = errors.New("the sign-in state does not match")
)

// Client runs sign-ins against one provider. It is safe for concurrent use.
type Client struct {
	cfg Config

	mu       sync.Mutex
	verifier *oidc.IDTokenVerifier
	oauth    *oauth2.Config
}

// New returns a client. It does not contact the provider.
func New(cfg Config) *Client {
	if cfg.GroupsClaim == "" {
		cfg.GroupsClaim = "groups"
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = http.DefaultClient
	}
	return &Client{cfg: cfg}
}

// discover loads the provider's configuration on first use, and again after a failure.
func (c *Client) discover(ctx context.Context) (*oidc.IDTokenVerifier, *oauth2.Config, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.verifier != nil {
		return c.verifier, c.oauth, nil
	}
	provider, err := oidc.NewProvider(c.httpContext(ctx), c.cfg.IssuerURL)
	if err != nil {
		return nil, nil, errors.Wrap(err, "reach the identity provider")
	}
	c.verifier = provider.Verifier(&oidc.Config{ClientID: c.cfg.ClientID})
	c.oauth = &oauth2.Config{
		ClientID:     c.cfg.ClientID,
		ClientSecret: c.cfg.ClientSecret,
		RedirectURL:  c.cfg.RedirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
	return c.verifier, c.oauth, nil
}

func (c *Client) httpContext(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, c.cfg.HTTPClient)
}

// Flow is one sign-in in progress: the values the browser carries from the start to the callback.
type Flow struct {
	State    string
	Nonce    string
	Verifier string // PKCE code verifier
}

// NewFlow returns fresh random values for one sign-in.
func NewFlow() (Flow, error) {
	state, err := randomValue()
	if err != nil {
		return Flow{}, err
	}
	nonce, err := randomValue()
	if err != nil {
		return Flow{}, err
	}
	return Flow{State: state, Nonce: nonce, Verifier: oauth2.GenerateVerifier()}, nil
}

// AuthCodeURL is where to send the browser to start flow.
func (c *Client) AuthCodeURL(ctx context.Context, flow Flow) (string, error) {
	_, oauth, err := c.discover(ctx)
	if err != nil {
		return "", err
	}
	return oauth.AuthCodeURL(flow.State, oidc.Nonce(flow.Nonce), oauth2.S256ChallengeOption(flow.Verifier)), nil
}

// Finish completes a sign-in at the callback. returnedState is the state from the callback URL. It
// checks the state, exchanges the code with the PKCE verifier, verifies the ID token (issuer,
// audience, signature, and expiry), and checks its nonce.
func (c *Client) Finish(ctx context.Context, flow Flow, returnedState, code string) (Identity, error) {
	if flow.State == "" || subtle.ConstantTimeCompare([]byte(flow.State), []byte(returnedState)) != 1 {
		return Identity{}, ErrStateMismatch
	}
	verifier, oauth, err := c.discover(ctx)
	if err != nil {
		return Identity{}, err
	}
	token, err := oauth.Exchange(c.httpContext(ctx), code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return Identity{}, errors.Wrap(err, "exchange the sign-in code")
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return Identity{}, ErrNoIDToken
	}
	return c.verify(ctx, verifier, raw, flow.Nonce)
}

// verify checks an ID token and returns the identity in it. The nonce must match.
func (c *Client) verify(ctx context.Context, verifier *oidc.IDTokenVerifier, raw, nonce string) (Identity, error) {
	token, err := verifier.Verify(c.httpContext(ctx), raw)
	if err != nil {
		return Identity{}, errors.Wrap(err, "verify the ID token")
	}
	if subtle.ConstantTimeCompare([]byte(token.Nonce), []byte(nonce)) != 1 {
		return Identity{}, ErrNonceMismatch
	}
	var claims map[string]interface{}
	if err := token.Claims(&claims); err != nil {
		return Identity{}, errors.Wrap(err, "read the ID token claims")
	}
	identity := Identity{Subject: token.Subject, Username: firstString(claims, "preferred_username", "email"), Groups: stringList(claims[c.cfg.GroupsClaim])}
	if identity.Username == "" {
		identity.Username = token.Subject
	}
	return identity, nil
}

func firstString(claims map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if value, ok := claims[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

// stringList reads a claim that holds a list of strings. Anything else yields no groups.
func stringList(value interface{}) []string {
	items, ok := value.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func randomValue() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errors.Wrap(err, "generate sign-in value")
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
