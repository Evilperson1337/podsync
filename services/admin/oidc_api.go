package admin

import (
	"net/http"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/oidcauth"
)

const (
	oidcPrefix     = "/api/v1/oidc/"
	oidcLoginPath  = oidcPrefix + "login"
	oidcReturnPath = oidcPrefix + "callback"
	// oidcFlowCookie carries one sign-in from its start to the callback. It is Lax, not Strict: the
	// provider sends the browser back with a cross-site redirect, and a Strict cookie would not be
	// sent with it.
	oidcFlowCookie = "__Host-podsync-oidc-admin"
	oidcFlowMaxAge = 600
)

// handleOIDCLogin starts a sign-in: it remembers the flow in a cookie and sends the browser to the
// identity provider.
func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	flow, err := oidcauth.NewFlow()
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	target, err := s.opts.OIDC.AuthCodeURL(r.Context(), flow)
	if err != nil {
		log.WithError(err).Warn("OIDC sign-in could not start")
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnavailable, Message: "the identity provider cannot be reached; local accounts still work"})
		return
	}
	http.SetCookie(w, flowCookie(strings.Join([]string{flow.State, flow.Nonce, flow.Verifier}, "."), oidcFlowMaxAge))
	http.Redirect(w, r, target, http.StatusFound)
}

// handleOIDCCallback finishes a sign-in. Only members of an administrator group get an admin
// session; anyone else is refused, and so is anyone in no listed group.
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	flow, ok := readFlow(r)
	http.SetCookie(w, flowCookie("", -1)) // A flow is used once.
	if !ok {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnauthenticated, Message: "this sign-in was not started here, or it took too long; start again"})
		return
	}
	q := r.URL.Query()
	if providerErr := q.Get("error"); providerErr != "" {
		log.WithField("error", providerErr).Warn("the identity provider refused the sign-in")
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnauthenticated, Message: "the identity provider refused the sign-in"})
		return
	}
	identity, err := s.opts.OIDC.Finish(r.Context(), flow, q.Get("state"), q.Get("code"))
	if err != nil {
		log.WithError(err).Warn("OIDC sign-in failed")
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnauthenticated, Message: "the sign-in could not be verified"})
		return
	}
	role := authz.RoleForGroups(identity.Groups, s.opts.Groups)
	if role != authz.RoleAdministrator {
		log.WithFields(log.Fields{"user": identity.Username, "role": string(role)}).Warn("OIDC sign-in refused: not in an administrator group")
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindForbidden, Message: "this account is not in an administrator group"})
		return
	}
	if err := s.opts.Sessions.Start(r.Context(), w, identity.Username, role, authz.MethodOIDC); err != nil {
		apierror.Write(w, r, err)
		return
	}
	log.WithField("user", identity.Username).Info("admin signed in through OIDC")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func flowCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     oidcFlowCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func readFlow(r *http.Request) (oidcauth.Flow, bool) {
	cookie, err := r.Cookie(oidcFlowCookie)
	if err != nil {
		return oidcauth.Flow{}, false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return oidcauth.Flow{}, false
	}
	return oidcauth.Flow{State: parts[0], Nonce: parts[1], Verifier: parts[2]}, true
}

// oidcEnabled reports whether OIDC sign-in is wired up.
func (s *Server) oidcEnabled() bool {
	return s.opts.OIDC != nil && s.sessionsEnabled()
}
