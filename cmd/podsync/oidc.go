package main

import (
	"net/url"
	"os"
	"strings"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/oidcauth"
)

// OIDCConfig is the [oidc] TOML section. It is deployment configuration; client_secret is a secret
// reference. Group-to-role mapping is in [access].
type OIDCConfig struct {
	IssuerURL        string `toml:"issuer_url" doc:"OpenID Connect issuer, for example https://keycloak.example.com/realms/podsync. Leave empty to turn OIDC sign-in off."`
	ClientID         string `toml:"client_id" doc:"Client ID registered with the identity provider."`
	ClientSecret     string `toml:"client_secret" secret:"true" doc:"Client secret, as env:NAME or file:PATH. A literal value works but logs a warning."`
	AdminRedirectURL string `toml:"admin_redirect_url" doc:"Admin callback URL registered with the provider: https://<admin host>/api/v1/oidc/callback."`
	GroupsClaim      string `toml:"groups_claim" doc:"ID token claim that lists the user's groups (default \"groups\"). Compared exactly, so a Keycloak full group path keeps its leading slash."`
}

// Enabled reports whether OIDC sign-in is configured.
func (c OIDCConfig) Enabled() bool { return strings.TrimSpace(c.IssuerURL) != "" }

func validateOIDC(c OIDCConfig) error {
	if !c.Enabled() {
		return nil
	}
	var result *multierror.Error
	at := func(err error, key string) {
		result = multierror.Append(result, configschema.NewFieldError(err, "oidc", key))
	}
	if !isHTTPURL(c.IssuerURL) {
		at(errors.Errorf("oidc.issuer_url %q must be an http or https URL", c.IssuerURL), "issuer_url")
	}
	if strings.TrimSpace(c.ClientID) == "" {
		at(errors.New("oidc.client_id is required when oidc.issuer_url is set"), "client_id")
	}
	if !isHTTPURL(c.AdminRedirectURL) {
		at(errors.New("oidc.admin_redirect_url must be the admin interface's full callback URL, ending in /api/v1/oidc/callback"), "admin_redirect_url")
	}
	return result.ErrorOrNil()
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// resolveSecretValue reads one secret: env:NAME and file:PATH are resolved, and anything else is a
// literal. The second result reports a literal, so the caller can warn. Errors name the variable or
// file, never the value.
func resolveSecretValue(field, value string) (string, bool, error) {
	switch {
	case strings.HasPrefix(value, envRefPrefix):
		name := strings.TrimPrefix(value, envRefPrefix)
		resolved, ok := os.LookupEnv(name)
		if !ok || strings.TrimSpace(resolved) == "" {
			return "", false, errors.Errorf("%s refers to environment variable %s, which is not set", field, name)
		}
		return strings.TrimSpace(resolved), false, nil
	case strings.HasPrefix(value, fileRefPrefix):
		path := strings.TrimPrefix(value, fileRefPrefix)
		data, err := os.ReadFile(path)
		if err != nil {
			return "", false, errors.Wrapf(err, "%s refers to file %s", field, path)
		}
		if strings.TrimSpace(string(data)) == "" {
			return "", false, errors.Errorf("%s refers to file %s, which is empty", field, path)
		}
		return strings.TrimSpace(string(data)), false, nil
	default:
		return value, value != "", nil
	}
}

// newOIDCClient builds the admin sign-in client, or returns nil when OIDC is off. It does not
// contact the provider.
func newOIDCClient(c OIDCConfig) (*oidcauth.Client, error) {
	if !c.Enabled() {
		return nil, nil
	}
	secret, literal, err := resolveSecretValue("oidc.client_secret", c.ClientSecret)
	if err != nil {
		return nil, err
	}
	if literal {
		log.Warn("oidc.client_secret is a literal value in the configuration file; move it to an environment variable (env:NAME) or a file (file:PATH)")
	}
	return oidcauth.New(oidcauth.Config{
		IssuerURL:    c.IssuerURL,
		ClientID:     c.ClientID,
		ClientSecret: secret,
		RedirectURL:  c.AdminRedirectURL,
		GroupsClaim:  c.GroupsClaim,
	}), nil
}
