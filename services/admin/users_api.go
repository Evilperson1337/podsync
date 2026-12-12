package admin

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
)

// userView is a local account as the admin UI sees it. The password hash is never sent.
type userView struct {
	Username string     `json:"username"`
	Role     authz.Role `json:"role"`
	Recovery bool       `json:"recovery"`
	Disabled bool       `json:"disabled"`
}

func viewOf(u LocalUser) userView {
	return userView{Username: u.Username, Role: u.Role, Recovery: u.Recovery, Disabled: u.Disabled}
}

type accessView struct {
	AdministratorGroups []string `json:"administrator_groups"`
	ListenerGroups      []string `json:"listener_groups"`
	OIDC                bool     `json:"oidc"`
}

var validUsername = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)

// registerUserRoutes adds account management, and changing your own password. Like every admin
// route, they are behind the single administrator check. The group mapping is deployment
// configuration, so it is read-only here.
func (s *Server) registerUserRoutes(mux *routeMux) {
	mux.HandleFunc("POST "+passwordPath, s.handleChangeOwnPassword)
	mux.HandleFunc("GET /api/v1/users", s.handleListUsers)
	mux.HandleFunc("POST /api/v1/users", s.handleCreateUser)
	mux.HandleFunc("POST /api/v1/users/{name}/disable", s.handleSetDisabled(true))
	mux.HandleFunc("POST /api/v1/users/{name}/enable", s.handleSetDisabled(false))
	mux.HandleFunc("POST /api/v1/users/{name}/password", s.handleSetPassword)
	mux.HandleFunc("GET /api/v1/access", s.handleAccess)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.opts.Users.ListUsers(r.Context())
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	out := make([]userView, 0, len(users))
	for _, u := range users {
		out = append(out, viewOf(u))
	}
	writeJSON(w, out)
}

func decodeBody(w http.ResponseWriter, r *http.Request, into interface{}) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(into); err != nil {
		apierror.Write(w, r, apierror.Invalid("the request body is not valid JSON", nil))
		return false
	}
	return true
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string     `json:"username"`
		Password string     `json:"password"`
		Role     authz.Role `json:"role"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	fields := map[string]string{}
	if !validUsername.MatchString(req.Username) {
		fields["username"] = "use 1 to 64 letters, digits, dots, dashes, underscores, or @"
	}
	if req.Role != authz.RoleAdministrator && req.Role != authz.RoleListener {
		fields["role"] = `must be "administrator" or "listener"`
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		fields["password"] = err.Error()
	}
	if len(fields) > 0 {
		apierror.Write(w, r, apierror.Invalid("the account is not valid", fields))
		return
	}
	if err := s.opts.Users.CreateUser(r.Context(), req.Username, hash, req.Role); err != nil {
		if errors.Is(err, ErrUserExists) {
			apierror.Write(w, r, apierror.Conflict("a user with that name already exists", ""))
			return
		}
		apierror.Write(w, r, err)
		return
	}
	log.WithFields(log.Fields{"user": req.Username, "role": req.Role, "by": UserFromContext(r.Context())}).Info("local account created")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(userView{Username: req.Username, Role: req.Role})
}

// lookupUser returns the account named in the path, or writes a 404.
func (s *Server) lookupUser(w http.ResponseWriter, r *http.Request) (LocalUser, bool) {
	user, found, err := s.opts.Users.LocalUser(r.Context(), r.PathValue("name"))
	if err != nil {
		apierror.Write(w, r, err)
		return LocalUser{}, false
	}
	if !found {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "no such user"})
		return LocalUser{}, false
	}
	return user, true
}

// handleSetDisabled disables or re-enables an account. Disabling also signs the user out
// everywhere. The recovery administrator cannot be disabled: it is the way in when the identity
// provider is down.
func (s *Server) handleSetDisabled(disabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := s.lookupUser(w, r)
		if !ok {
			return
		}
		if disabled && user.Recovery {
			apierror.Write(w, r, apierror.Invalid("the recovery administrator cannot be disabled; it is the way in when the identity provider is down", nil))
			return
		}
		if err := s.opts.Users.SetDisabled(r.Context(), user.Username, disabled); err != nil {
			apierror.Write(w, r, err)
			return
		}
		if disabled {
			if err := s.opts.Users.EndSessions(r.Context(), user.Username); err != nil {
				apierror.Write(w, r, err)
				return
			}
		}
		log.WithFields(log.Fields{"user": user.Username, "disabled": disabled, "by": UserFromContext(r.Context())}).Info("local account updated")
		user.Disabled = disabled
		writeJSON(w, viewOf(user))
	}
}

// handleSetPassword replaces an account's password and signs the user out everywhere, so a
// session opened with the old password does not outlive it.
func (s *Server) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	user, ok := s.lookupUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		apierror.Write(w, r, apierror.Invalid("the password is not valid", map[string]string{"password": err.Error()}))
		return
	}
	if err := s.opts.Users.SetPasswordHash(r.Context(), user.Username, hash); err != nil {
		apierror.Write(w, r, err)
		return
	}
	if err := s.opts.Users.EndSessions(r.Context(), user.Username); err != nil {
		apierror.Write(w, r, err)
		return
	}
	log.WithFields(log.Fields{"user": user.Username, "by": UserFromContext(r.Context())}).Info("local account password reset")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAccess(w http.ResponseWriter, _ *http.Request) {
	groups := s.opts.Groups
	writeJSON(w, accessView{
		AdministratorGroups: nonNil(groups.Administrators),
		ListenerGroups:      nonNil(groups.Listeners),
		OIDC:                s.oidcEnabled(),
	})
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
