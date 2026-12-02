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

func (a *authenticator) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.sessions != nil {
			p, err := a.sessions.Principal(r.Context(), r)
			if err != nil {
				apierror.Write(w, r, err)
				return
			}
			if p.Authenticated {
				if err := authz.Authorize(p, authz.ActionAdminister); err != nil {
					apierror.Write(w, r, err)
					return
				}
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey, p.User)))
				return
			}
		}
		var (
			user string
			ok   bool
		)
		switch a.mode {
		case AuthProxy:
			user, ok = a.proxyUser(w, r)
		case AuthPassword:
			user, ok = a.passwordUser(w, r)
		default:
			http.Error(w, "admin authentication is not configured", http.StatusInternalServerError)
			return
		}
		if !ok {
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey, user)))
	})
}

// proxyUser accepts the user header only from a trusted proxy. The direct peer address is used,
// never X-Forwarded-For, which clients can set themselves.
func (a *authenticator) proxyUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	ip := peerIP(r)
	if ip == nil || !containsIP(a.trusted, ip) {
		log.WithFields(log.Fields{"remote_addr": r.RemoteAddr, "path": r.URL.Path}).Warn("admin request rejected: not from a trusted proxy")
		http.Error(w, "forbidden: admin requests must come through the configured reverse proxy", http.StatusForbidden)
		return "", false
	}
	user := strings.TrimSpace(r.Header.Get(a.userHeader))
	if user == "" {
		log.WithFields(log.Fields{"remote_addr": r.RemoteAddr, "header": a.userHeader}).Warn("admin request rejected: no authenticated user header")
		http.Error(w, "unauthorized: the reverse proxy did not provide an authenticated user in "+a.userHeader, http.StatusUnauthorized)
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
			http.Error(w, err.Error(), http.StatusTooManyRequests)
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
	w.Header().Set("WWW-Authenticate", `Basic realm="Podsync admin", charset="UTF-8"`)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
	return "", false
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
			http.Error(w, "forbidden: missing "+csrfHeader+" header", http.StatusForbidden)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "forbidden: cross-site request", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			parsed, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(parsed.Host, r.Host) {
				http.Error(w, "forbidden: cross-origin request", http.StatusForbidden)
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
