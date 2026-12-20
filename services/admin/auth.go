package admin

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"

	log "github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/loginlimit"
	"github.com/mxpv/podsync/pkg/session"
)

type contextKey string

const userContextKey contextKey = "admin-user"

// UserFromContext returns the authenticated admin user name.
func UserFromContext(ctx context.Context) string {
	user, _ := ctx.Value(userContextKey).(string)
	return user
}

// csrfHeader must accompany every state-changing request. Browsers cannot send custom headers
// cross-origin without a CORS preflight, which the admin interface never allows.
const csrfHeader = "X-Podsync-Admin"

// authenticator enforces the configured authentication mode.
type authenticator struct {
	mode         string
	trusted      []*net.IPNet
	userHeader   string
	username     string
	passwordHash []byte
	limiter      *loginlimit.Limiter
	// sessions, when set, lets a signed-in administrator through without Basic or proxy credentials.
	sessions *session.Manager
}

func newAuthenticator(cfg Config) (*authenticator, error) {
	auth := &authenticator{
		mode:         cfg.Auth,
		userHeader:   cfg.UserHeader,
		username:     cfg.Username,
		passwordHash: []byte(cfg.PasswordHash),
		limiter:      loginlimit.New(loginlimit.Default),
	}
	// Proxy mode needs trusted proxies. Password mode uses them, when set, to find the real client
	// address behind a reverse proxy for rate limiting.
	if cfg.Auth == AuthProxy || len(cfg.TrustedProxies) > 0 {
		trusted, err := parseTrustedProxies(cfg.TrustedProxies)
		if err != nil {
			return nil, err
		}
		auth.trusted = trusted
	}
	return auth, nil
}

// wrap authenticates the request and puts who made it in the context. It decides nothing about
// access: authorize does that, for every route, with authz.Authorize.
func (a *authenticator) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.sessions != nil {
			p, err := a.sessions.Principal(r.Context(), r)
			if err != nil {
				apierror.Write(w, r, err)
				return
			}
			if p.Authenticated {
				next.ServeHTTP(w, withPrincipal(r, p))
				return
			}
		}
		if a.sessions != nil && isPageNavigation(r) && !a.presentsCredentials(r) {
			http.Redirect(w, r, signInURL(r), http.StatusSeeOther)
			return
		}
		var (
			user   string
			ok     bool
			method authz.Method
		)
		switch a.mode {
		case AuthProxy:
			user, ok = a.proxyUser(w, r)
			method = authz.MethodProxy
		case AuthPassword:
			user, ok = a.passwordUser(w, r)
			method = authz.MethodBasic
		default:
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindInternal, Message: "admin authentication is not configured"})
			return
		}
		if !ok {
			return
		}
		// The reverse proxy and the Basic password both stand for the administrator.
		next.ServeHTTP(w, withPrincipal(r, authz.Principal{User: user, Role: authz.RoleAdministrator, Authenticated: true, Method: method}))
	})
}

type principalKey struct{}

func withPrincipal(r *http.Request, p authz.Principal) *http.Request {
	ctx := context.WithValue(r.Context(), userContextKey, p.User)
	return r.WithContext(context.WithValue(ctx, principalKey{}, p))
}

// PrincipalFromContext returns who made the request. Outside wrap it is anonymous.
func PrincipalFromContext(ctx context.Context) authz.Principal {
	p, _ := ctx.Value(principalKey{}).(authz.Principal)
	return p
}

// authorize is the single access check on every admin route: everything the admin server serves
// is management, so every route needs authz.ActionAdminister.
func authorize(action authz.Action, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := authz.Authorize(PrincipalFromContext(r.Context()), action); err != nil {
			apierror.Write(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// proxyUser accepts the user header only from a trusted proxy. The direct peer address is used,
// never X-Forwarded-For, which clients can set themselves.
func (a *authenticator) proxyUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	ip := peerIP(r)
	if ip == nil || !containsIP(a.trusted, ip) {
		log.WithFields(log.Fields{"remote_addr": r.RemoteAddr, "path": r.URL.Path}).Warn("admin request rejected: not from a trusted proxy")
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindForbidden, Message: "admin requests must come through the configured reverse proxy"})
		return "", false
	}
	user := strings.TrimSpace(r.Header.Get(a.userHeader))
	if user == "" {
		log.WithFields(log.Fields{"remote_addr": r.RemoteAddr, "header": a.userHeader}).Warn("admin request rejected: no authenticated user header")
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnauthenticated, Message: "the reverse proxy did not provide an authenticated user in " + a.userHeader})
		return "", false
	}
	return user, true
}

// passwordUser checks HTTP Basic credentials, under the limits in loginlimit: 5 failures lock the
// account for 15 minutes, and one address may fail 20 times in 15 minutes. Basic auth sends the
// credentials with every request, so only failed checks count against the address; counting every
// request would lock out normal use.
func (a *authenticator) passwordUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	client := r.RemoteAddr
	if ip := loginlimit.ClientAddress(r, a.trusted); ip != nil {
		client = ip.String()
	}
	user, password, ok := r.BasicAuth()
	if ok {
		if err := a.limiter.Allow(user, client); err != nil {
			log.WithFields(log.Fields{"client": client, "user": user}).Warn("admin login refused: " + err.Error())
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindRateLimited, Message: err.Error()})
			return "", false
		}
		userMatch := subtle.ConstantTimeCompare([]byte(user), []byte(a.username)) == 1
		// Always run bcrypt so timing does not reveal whether the user name was right.
		passwordMatch := bcrypt.CompareHashAndPassword(a.passwordHash, []byte(password)) == nil
		if userMatch && passwordMatch {
			a.limiter.RecordSuccess(user)
			return user, true
		}
		a.limiter.RecordAttempt(client)
		a.limiter.RecordFailure(user)
		log.WithField("client", client).Warn("admin login failed")
	}
	if wantsChallenge(r) {
		w.Header().Set("WWW-Authenticate", `Basic realm="Podsync admin", charset="UTF-8"`)
	}
	apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnauthenticated, Message: "sign in to the admin interface"})
	return "", false
}

// wantsChallenge reports whether a 401 should carry a Basic challenge. A Basic challenge makes the
// browser show its own password prompt over the page, or, headless, wait for one. So there is none
// for a request from Podsync's own pages, which handle a 401 themselves, and none for a media
// element's, such as the player's next range after the session ended. A media element cannot set
// the app header, but its requests carry Range, and Sec-Fetch-Dest where the browser sends it.
func wantsChallenge(r *http.Request) bool {
	if r.Header.Get(csrfHeader) != "" || r.Header.Get("Range") != "" {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "audio", "video", "track":
		return false
	}
	return true
}

// requireSameOrigin rejects state-changing requests that could come from another site.
func requireSameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get(csrfHeader) == "" {
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindForbidden, Message: "missing " + csrfHeader + " header"})
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindForbidden, Message: "cross-site request"})
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			parsed, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(parsed.Host, r.Host) {
				apierror.Write(w, r, &apierror.Error{Kind: apierror.KindForbidden, Message: "cross-origin request"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// securityHeaders sets restrictive browser policies for the admin interface.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func peerIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(host)
}

func containsIP(networks []*net.IPNet, ip net.IP) bool {
	for _, network := range networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// isPageNavigation reports whether a browser is loading a page, as opposed to a script or the UI
// calling the API. Only page loads are sent to the sign-in page; API calls keep their 401.
func isPageNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/debug/") {
		return false
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// signInURL is the sign-in page, carrying the page that was asked for so that signing in returns
// to it. The sign-in page checks that next is a path on this server before going there.
func signInURL(r *http.Request) string {
	next := r.URL.RequestURI()
	if next == "/" {
		return loginPage
	}
	return loginPage + "?" + url.Values{"next": {next}}.Encode()
}

// presentsCredentials reports whether the request carries the configured mode's credentials:
// Basic credentials in password mode, or a user header from a trusted proxy in proxy mode.
func (a *authenticator) presentsCredentials(r *http.Request) bool {
	switch a.mode {
	case AuthPassword:
		return r.Header.Get("Authorization") != ""
	case AuthProxy:
		ip := peerIP(r)
		return ip != nil && containsIP(a.trusted, ip) && strings.TrimSpace(r.Header.Get(a.userHeader)) != ""
	}
	return false
}
