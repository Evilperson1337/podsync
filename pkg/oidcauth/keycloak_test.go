package oidcauth

// Tests against a real Keycloak, the reference provider in docs/wayfinder/tickets/0014-phase-3-details.md.
// They are skipped unless PODSYNC_KEYCLOAK_ISSUER is set, so CI does not need Keycloak. To run them:
//
//	docker run -d --name podsync-keycloak -p 127.0.0.1:18180:8080 \
//	  -e KC_BOOTSTRAP_ADMIN_USERNAME=admin -e KC_BOOTSTRAP_ADMIN_PASSWORD=admin \
//	  -v "$PWD/pkg/oidcauth/testdata/keycloak-realm.json:/opt/keycloak/data/import/realm.json:ro" \
//	  quay.io/keycloak/keycloak:26.0 start-dev --import-realm
//	PODSYNC_KEYCLOAK_ISSUER=http://127.0.0.1:18180/realms/podsync-test go test ./pkg/oidcauth/ -run Keycloak -v
//
// The realm in testdata is synthetic: one client, two groups, and three users.

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	keycloakClientID     = "podsync"
	keycloakClientSecret = "synthetic-test-secret"
	keycloakRedirect     = "http://podsync.test/api/v1/oidc/callback"
)

func keycloakIssuer(t *testing.T) string {
	t.Helper()
	issuer := os.Getenv("PODSYNC_KEYCLOAK_ISSUER")
	if issuer == "" {
		t.Skip("set PODSYNC_KEYCLOAK_ISSUER to run the Keycloak tests")
	}
	return issuer
}

func keycloakClient(issuer string) *Client {
	return New(Config{IssuerURL: issuer, ClientID: keycloakClientID, ClientSecret: keycloakClientSecret, RedirectURL: keycloakRedirect})
}

var loginFormAction = regexp.MustCompile(`<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`)

// browserSignIn does what a person would: open the provider's login page, submit the form, and
// follow redirects until the provider sends the browser to the callback. It returns that URL.
func browserSignIn(t *testing.T, authURL, username, password string) *url.URL {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	browser := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(req.URL.String(), keycloakRedirect) {
			return http.ErrUseLastResponse
		}
		return nil
	}}

	page, err := browser.Get(authURL)
	require.NoError(t, err)
	body, err := io.ReadAll(page.Body)
	_ = page.Body.Close()
	require.NoError(t, err)
	match := loginFormAction.FindSubmatch(body)
	require.NotNil(t, match, "the Keycloak login form was not found")

	resp, err := browser.PostForm(html.UnescapeString(string(match[1])), url.Values{"username": {username}, "password": {password}})
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusFound, resp.StatusCode, "Keycloak did not redirect back after sign-in")
	callback, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	return callback
}

func startKeycloakSignIn(t *testing.T, c *Client) (Flow, string) {
	t.Helper()
	flow, err := NewFlow()
	require.NoError(t, err)
	authURL, err := c.AuthCodeURL(context.Background(), flow)
	require.NoError(t, err)
	return flow, authURL
}

func TestKeycloakSignInWithAValidToken(t *testing.T) {
	c := keycloakClient(keycloakIssuer(t))
	flow, authURL := startKeycloakSignIn(t, c)
	callback := browserSignIn(t, authURL, "ada", "synthetic-ada-pw")

	identity, err := c.Finish(context.Background(), flow, callback.Query().Get("state"), callback.Query().Get("code"))
	require.NoError(t, err)
	assert.Equal(t, "ada", identity.Username)
	assert.Contains(t, identity.Groups, "podsync-admins", "the group mapper puts groups in the ID token")
	assert.NotEmpty(t, identity.Subject)
}

func TestKeycloakGroupsForOtherUsers(t *testing.T) {
	c := keycloakClient(keycloakIssuer(t))
	for user, want := range map[string][]string{"lin": {"family"}, "nob": nil} {
		flow, authURL := startKeycloakSignIn(t, c)
		callback := browserSignIn(t, authURL, user, "synthetic-"+user+"-pw")
		identity, err := c.Finish(context.Background(), flow, callback.Query().Get("state"), callback.Query().Get("code"))
		require.NoError(t, err, user)
		assert.ElementsMatch(t, want, identity.Groups, user)
	}
}

func TestKeycloakWrongStateIsRejected(t *testing.T) {
	c := keycloakClient(keycloakIssuer(t))
	flow, authURL := startKeycloakSignIn(t, c)
	callback := browserSignIn(t, authURL, "ada", "synthetic-ada-pw")
	_, err := c.Finish(context.Background(), flow, "forged", callback.Query().Get("code"))
	assert.True(t, errors.Is(err, ErrStateMismatch))
}

func TestKeycloakWrongNonceIsRejected(t *testing.T) {
	c := keycloakClient(keycloakIssuer(t))
	flow, authURL := startKeycloakSignIn(t, c)
	callback := browserSignIn(t, authURL, "ada", "synthetic-ada-pw")
	tampered := flow
	tampered.Nonce = "not-the-nonce"
	_, err := c.Finish(context.Background(), tampered, callback.Query().Get("state"), callback.Query().Get("code"))
	assert.True(t, errors.Is(err, ErrNonceMismatch), "got %v", err)
}

func TestKeycloakWrongVerifierIsRejected(t *testing.T) {
	c := keycloakClient(keycloakIssuer(t))
	flow, authURL := startKeycloakSignIn(t, c)
	callback := browserSignIn(t, authURL, "ada", "synthetic-ada-pw")
	other, err := NewFlow()
	require.NoError(t, err)
	stolen := flow
	stolen.Verifier = other.Verifier
	_, err = c.Finish(context.Background(), stolen, callback.Query().Get("state"), callback.Query().Get("code"))
	assert.Error(t, err, "Keycloak enforces PKCE")
}

// A real Keycloak ID token, checked against verifiers that expect something else.
func TestKeycloakTokenFailsForTheWrongAudienceIssuerOrSignature(t *testing.T) {
	issuer := keycloakIssuer(t)
	ctx := context.Background()
	token := keycloakIDToken(t, issuer, "ada", "synthetic-ada-pw")

	provider, err := oidc.NewProvider(ctx, issuer)
	require.NoError(t, err)

	_, err = provider.Verifier(&oidc.Config{ClientID: keycloakClientID}).Verify(ctx, token)
	require.NoError(t, err, "the untouched token verifies")

	_, err = provider.Verifier(&oidc.Config{ClientID: "someone-else"}).Verify(ctx, token)
	assert.ErrorContains(t, err, "audience", "wrong audience")

	master, err := oidc.NewProvider(ctx, strings.Replace(issuer, "/realms/podsync-test", "/realms/master", 1))
	require.NoError(t, err)
	_, err = master.Verifier(&oidc.Config{ClientID: keycloakClientID}).Verify(ctx, token)
	assert.Error(t, err, "a token from another realm is refused")

	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	forged := parts[0] + "." + parts[1] + "." + strings.Repeat("A", len(parts[2]))
	_, err = provider.Verifier(&oidc.Config{ClientID: keycloakClientID}).Verify(ctx, forged)
	assert.ErrorContains(t, err, "signature", "wrong signature")
}

// keycloakIDToken gets a real ID token through Keycloak's password grant. The full browser flow is
// covered above; this is only to have a token to check against wrong verifiers.
func keycloakIDToken(t *testing.T, issuer, username, password string) string {
	t.Helper()
	resp, err := http.PostForm(issuer+"/protocol/openid-connect/token", url.Values{
		"grant_type":    {"password"},
		"client_id":     {keycloakClientID},
		"client_secret": {keycloakClientSecret},
		"username":      {username},
		"password":      {password},
		"scope":         {"openid"},
	})
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	match := regexp.MustCompile(`"id_token":"([^"]+)"`).FindSubmatch(body)
	require.NotNil(t, match, "no ID token in the response")
	return string(match[1])
}
