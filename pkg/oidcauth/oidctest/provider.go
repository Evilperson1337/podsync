// Package oidctest is a fake OpenID Connect provider for tests. It serves discovery and keys,
// signs users in without a browser, checks PKCE at the token endpoint, and issues signed ID tokens.
// Switches on Provider make the next token wrong in exactly one way, so tests can check that each
// mistake is rejected.
package oidctest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// User is someone who can sign in at the fake provider.
type User struct {
	Subject  string
	Username string
	Groups   []string
}

type grant struct {
	user      User
	nonce     string
	challenge string
	redirect  string
}

// Provider is a running fake identity provider.
type Provider struct {
	Server       *httptest.Server
	ClientID     string
	ClientSecret string

	// Switches for the next token. Each makes it wrong in one way.
	WrongIssuer   bool
	WrongAudience bool
	WrongKey      bool
	WrongNonce    bool
	Expired       bool
	OmitIDToken   bool

	key      *rsa.PrivateKey
	otherKey *rsa.PrivateKey
	mu       sync.Mutex
	codes    map[string]grant
}

// New starts a provider for one test. It stops when the test ends.
func New(t *testing.T) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{ClientID: "podsync", ClientSecret: "test-secret", key: key, otherKey: other, codes: map[string]grant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /keys", p.keys)
	mux.HandleFunc("POST /token", p.token)
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Server.Close)
	return p
}

// Issuer is the provider's issuer URL.
func (p *Provider) Issuer() string { return p.Server.URL }

// SignIn stands in for the user signing in at the provider. It takes the URL the client sent the
// browser to, and returns the callback URL the provider would redirect back to, with a code.
func (p *Provider) SignIn(t *testing.T, authURL string, user User) string {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatalf("sign-in did not use PKCE: %s", authURL)
	}
	code := randomString(t)
	p.mu.Lock()
	p.codes[code] = grant{user: user, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")}
	p.mu.Unlock()
	callback, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		t.Fatal(err)
	}
	cq := callback.Query()
	cq.Set("code", code)
	cq.Set("state", q.Get("state"))
	callback.RawQuery = cq.Encode()
	return callback.String()
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]interface{}{
		"issuer":                                p.Issuer(),
		"authorization_endpoint":                p.Issuer() + "/auth",
		"token_endpoint":                        p.Issuer() + "/token",
		"jwks_uri":                              p.Issuer() + "/keys",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
	})
}

func (p *Provider) keys(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &p.key.PublicKey, KeyID: "main", Algorithm: "RS256", Use: "sig"}}})
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != p.ClientID || secret != p.ClientSecret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	p.mu.Lock()
	g, found := p.codes[r.PostForm.Get("code")]
	delete(p.codes, r.PostForm.Get("code"))
	p.mu.Unlock()
	if !found {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		http.Error(w, `{"error":"invalid_grant","error_description":"PKCE verification failed"}`, http.StatusBadRequest)
		return
	}
	if r.PostForm.Get("redirect_uri") != g.redirect {
		http.Error(w, `{"error":"invalid_grant","error_description":"redirect_uri mismatch"}`, http.StatusBadRequest)
		return
	}
	response := map[string]interface{}{"access_token": "access", "token_type": "Bearer", "expires_in": 300}
	if !p.OmitIDToken {
		response["id_token"] = p.idToken(g)
	}
	writeJSON(w, response)
}

func (p *Provider) idToken(g grant) string {
	now := time.Now()
	issuer, audience, nonce, key := p.Issuer(), p.ClientID, g.nonce, p.key
	expiry := now.Add(5 * time.Minute)
	if p.WrongIssuer {
		issuer = "https://elsewhere.example.test"
	}
	if p.WrongAudience {
		audience = "someone-else"
	}
	if p.WrongNonce {
		nonce = "not-the-nonce"
	}
	if p.WrongKey {
		key = p.otherKey
	}
	if p.Expired {
		expiry = now.Add(-time.Minute)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "main"))
	if err != nil {
		panic(err)
	}
	claims := map[string]interface{}{
		"iss":                issuer,
		"aud":                audience,
		"sub":                g.user.Subject,
		"preferred_username": g.user.Username,
		"groups":             g.user.Groups,
		"nonce":              nonce,
		"iat":                now.Unix(),
		"exp":                expiry.Unix(),
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		panic(err)
	}
	return raw
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func randomString(t *testing.T) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}
