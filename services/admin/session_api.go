package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/loginlimit"
	"github.com/mxpv/podsync/pkg/session"
)

// LocalUser is a local account.
type LocalUser struct {
	Username     string
	PasswordHash string
	Role         authz.Role
	Recovery     bool
	Disabled     bool
}

// UserDirectory holds the local accounts.
type UserDirectory interface {
	// LocalUser returns the account with that username, and whether there is one.
	LocalUser(ctx context.Context, username string) (LocalUser, bool, error)
	// ListUsers returns every local account.
	ListUsers(ctx context.Context) ([]LocalUser, error)
	// CreateUser adds an account; ErrUserExists when the username is taken.
	CreateUser(ctx context.Context, username, passwordHash string, role authz.Role) error
	// SetDisabled disables or re-enables an account; ErrNoSuchUser when there is none.
	SetDisabled(ctx context.Context, username string, disabled bool) error
	// SetDisabledAndEndSessions atomically updates the account and, when disabling, ends its sessions.
	SetDisabledAndEndSessions(ctx context.Context, username string, disabled bool) error
	// SetPasswordHash replaces an account's password; ErrNoSuchUser when there is none.
	SetPasswordHash(ctx context.Context, username, passwordHash string) error
	// SetPasswordHashAndEndSessions atomically replaces the password and ends the user's sessions.
	SetPasswordHashAndEndSessions(ctx context.Context, username, passwordHash string) error
	// EndSessions signs the user out everywhere.
	EndSessions(ctx context.Context, username string) error
}

var (
	// ErrUserExists means the username is already taken.
	ErrUserExists = errors.New("a user with that name already exists")
	// ErrNoSuchUser means there is no local account with that username.
	ErrNoSuchUser = errors.New("no such user")
)

const (
	sessionPath = "/api/v1/session"
	methodsPath = sessionPath + "/methods"
	// passwordPath changes the signed-in user's own password. Unlike the paths above it is not
	// public: it sits behind sign-in and the administrator check like every other admin route.
	passwordPath = sessionPath + "/password"
	// loginPage is the browser sign-in page. It and the files it needs are served without sign-in.
	loginPage = "/login.html"
)

// publicFiles are the UI files the sign-in page needs before anyone is signed in.
var publicFiles = map[string]bool{loginPage: true, "/login.js": true, "/app.css": true}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type sessionResponse struct {
	User string     `json:"user"`
	Role authz.Role `json:"role"`
}

// currentSession is GET /api/v1/session: who, how they signed in, and when the session ends. It
// ends IdleTimeoutSeconds after its last use, and at ExpiresAt however active it is.
type currentSession struct {
	sessionResponse
	Method             authz.Method `json:"method"`
	StartedAt          time.Time    `json:"started_at"`
	ExpiresAt          time.Time    `json:"expires_at"`
	IdleTimeoutSeconds int          `json:"idle_timeout_seconds"`
}

// sessionRoutes serves sign-in, sign-out, and the current session. They sit outside the Basic and
// proxy check, so someone can sign in without already being signed in.
func (s *Server) sessionRoutes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+sessionPath, s.handleLogin)
	mux.HandleFunc("DELETE "+sessionPath, s.handleLogout)
	mux.HandleFunc("GET "+sessionPath, s.handleSession)
	mux.HandleFunc("GET "+methodsPath, s.handleMethods)
	for file := range publicFiles {
		mux.Handle("GET "+file, s.static)
	}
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
	if err := s.opts.Sessions.Start(r.Context(), w, user.Username, user.Role, authz.MethodPassword); err != nil {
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
	record, found, err := s.opts.Sessions.Current(r.Context(), r)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if !found {
		apierror.Write(w, r, authz.ErrUnauthenticated)
		return
	}
	writeJSON(w, currentSession{
		sessionResponse:    sessionResponse{User: record.User, Role: record.Role},
		Method:             record.Method,
		StartedAt:          record.CreatedAt,
		ExpiresAt:          record.ExpiresAt(),
		IdleTimeoutSeconds: int(session.IdleTimeout.Seconds()),
	})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// handleChangeOwnPassword changes the signed-in user's own password. The account is always the
// caller's: it comes from the session, never from the path or the body. Only a session started
// with a local password qualifies; any other sign-in has its password managed elsewhere (409).
//
// The current password is checked like a sign-in: under the same limits in pkg/loginlimit, shared
// with sign-in, so wrong guesses here lock the account for sign-in too. A wrong current password is
// 403, not 401, because the session stays valid. On success every session of the user ends and
// this browser gets a new one in the same response, so a session token from before the change,
// this one included, no longer works anywhere.
func (s *Server) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	p := PrincipalFromContext(r.Context())
	switch p.Method {
	case authz.MethodPassword:
	case authz.MethodUnknown:
		apierror.Write(w, r, apierror.Conflict("this session does not record how you signed in; sign out, sign in with your password, and try again", ""))
		return
	default:
		apierror.Write(w, r, apierror.Conflict("this account's password is managed elsewhere: "+managedBy(p.Method), ""))
		return
	}
	var req changePasswordRequest
	if !decodeBody(w, r, &req) {
		return
	}
	client := r.RemoteAddr
	if ip := loginlimit.ClientAddress(r, s.auth.trusted); ip != nil {
		client = ip.String()
	}
	if err := s.auth.limiter.Allow(p.User, client); err != nil {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindRateLimited, Message: err.Error()})
		return
	}
	fields := map[string]string{}
	if req.CurrentPassword == "" {
		fields["current_password"] = "enter your current password"
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		fields["new_password"] = err.Error()
	}
	if len(fields) > 0 {
		apierror.Write(w, r, apierror.Invalid("the password was not changed", fields))
		return
	}
	s.auth.limiter.RecordAttempt(client)

	user, found, err := s.opts.Users.LocalUser(r.Context(), p.User)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	// Always run bcrypt, as sign-in does, so the time taken reveals nothing about the account.
	current := user.PasswordHash
	if !found {
		current = dummyHash()
	}
	match := bcrypt.CompareHashAndPassword([]byte(current), []byte(req.CurrentPassword)) == nil
	if !found || user.Disabled || !match {
		s.auth.limiter.RecordFailure(p.User)
		log.WithFields(log.Fields{"user": p.User, "client": client}).Warn("password change refused: wrong current password")
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindForbidden, Message: "the current password is wrong"})
		return
	}
	s.auth.limiter.RecordSuccess(p.User)

	if err := s.opts.Users.SetPasswordHashAndEndSessions(r.Context(), user.Username, hash); err != nil {
		apierror.Write(w, r, err)
		return
	}
	if err := s.opts.Sessions.Start(r.Context(), w, user.Username, user.Role, authz.MethodPassword); err != nil {
		apierror.Write(w, r, err)
		return
	}
	log.WithField("user", user.Username).Info("password changed; every other session ended")
	w.WriteHeader(http.StatusNoContent)
}

// managedBy says where the password of an account signed in by method is changed.
func managedBy(method authz.Method) string {
	switch method {
	case authz.MethodOIDC:
		return "change it with your identity provider"
	case authz.MethodProxy:
		return "change it where your reverse proxy signs you in"
	default:
		return "change admin.password_hash in the configuration file"
	}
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

// isPublic reports whether a path is served without sign-in: the sign-in endpoints and page.
func (s *Server) isPublic(path string) bool {
	return path == sessionPath || path == methodsPath || publicFiles[path] ||
		(s.oidcEnabled() && strings.HasPrefix(path, oidcPrefix))
}

// handleMethods tells the sign-in page which ways to sign in are on.
func (s *Server) handleMethods(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]bool{"password": true, "oidc": s.oidcEnabled()})
}
