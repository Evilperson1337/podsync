package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	log "github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/loginlimit"
)

// LocalUser is a local account, as the admin server needs it to sign someone in.
type LocalUser struct {
	Username     string
	PasswordHash string
	Role         authz.Role
	Disabled     bool
}

// UserDirectory looks up local accounts.
type UserDirectory interface {
	// LocalUser returns the account with that username, and whether there is one.
	LocalUser(ctx context.Context, username string) (LocalUser, bool, error)
}

const sessionPath = "/api/v1/session"

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type sessionResponse struct {
	User string     `json:"user"`
	Role authz.Role `json:"role"`
}

// sessionRoutes serves sign-in, sign-out, and the current session. They sit outside the Basic and
// proxy check, so someone can sign in without already being signed in.
func (s *Server) sessionRoutes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+sessionPath, s.handleLogin)
	mux.HandleFunc("DELETE "+sessionPath, s.handleLogout)
	mux.HandleFunc("GET "+sessionPath, s.handleSession)
	if s.oidcEnabled() {
		mux.HandleFunc("GET "+oidcLoginPath, s.handleOIDCLogin)
		mux.HandleFunc("GET "+oidcReturnPath, s.handleOIDCCallback)
	}
	return requireSameOrigin(mux)
}

// handleLogin signs a local administrator in. Every attempt counts against the client address,
// and every failure against the account, under the limits in pkg/loginlimit.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil || req.Username == "" {
		apierror.Write(w, r, apierror.Invalid("send a username and password", nil))
		return
	}
	client := r.RemoteAddr
	if ip := loginlimit.ClientAddress(r, s.auth.trusted); ip != nil {
		client = ip.String()
	}
	if err := s.auth.limiter.Allow(req.Username, client); err != nil {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindRateLimited, Message: err.Error()})
		return
	}
	s.auth.limiter.RecordAttempt(client)

	user, found, err := s.opts.Users.LocalUser(r.Context(), req.Username)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	// Always run bcrypt, so the time taken does not reveal whether the account exists.
	hash := user.PasswordHash
	if !found {
		hash = dummyHash()
	}
	passwordMatch := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) == nil
	if !found || user.Disabled || !passwordMatch {
		s.auth.limiter.RecordFailure(req.Username)
		log.WithField("client", client).Warn("admin sign-in failed")
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnauthenticated, Message: "wrong username or password"})
		return
	}
	s.auth.limiter.RecordSuccess(req.Username)
	if user.Role != authz.RoleAdministrator {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindForbidden, Message: "this account cannot use the admin interface"})
		return
	}
	if err := s.opts.Sessions.Start(r.Context(), w, user.Username, user.Role); err != nil {
		apierror.Write(w, r, err)
		return
	}
	log.WithField("user", user.Username).Info("admin signed in")
	writeJSON(w, sessionResponse{User: user.Username, Role: user.Role})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Sessions.End(r.Context(), w, r); err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	p, err := s.opts.Sessions.Principal(r.Context(), r)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if !p.Authenticated {
		apierror.Write(w, r, authz.ErrUnauthenticated)
		return
	}
	writeJSON(w, sessionResponse{User: p.User, Role: p.Role})
}

var (
	dummyHashOnce sync.Once
	dummyHashVal  string
)

// dummyHash is a valid bcrypt hash that no password matches, used to keep failed lookups as slow
// as real checks.
func dummyHash() string {
	dummyHashOnce.Do(func() {
		hash, err := bcrypt.GenerateFromPassword([]byte("podsync-no-such-user"), bcrypt.DefaultCost)
		if err == nil {
			dummyHashVal = string(hash)
		}
	})
	return dummyHashVal
}

// sessionsEnabled reports whether sign-in through sessions is wired up.
func (s *Server) sessionsEnabled() bool {
	return s.opts.Sessions != nil && s.opts.Users != nil
}
