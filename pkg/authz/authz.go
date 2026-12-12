// Package authz decides who may do what. There are two installation-wide roles, administrator
// and listener, and one function, Authorize, that every route calls. Decisions:
// docs/wayfinder/tickets/0009-launch-auth.md and 0013-phase-3-access-control.md.
package authz

import "errors"

// Role is a user's installation-wide role. Per-feed grants are not part of the model.
type Role string

const (
	// RoleNone is a signed-in user with no matching group. They can do nothing beyond public reads.
	RoleNone Role = ""
	// RoleListener can sign in to the player and manage their own playback and subscriptions.
	RoleListener Role = "listener"
	// RoleAdministrator can change management settings and operate the service.
	RoleAdministrator Role = "administrator"
)

// Method is how a principal proved who they are. It decides nothing about access; the Account
// page shows it, and only a session started with a local password can change that password.
type Method string

const (
	// MethodUnknown is an anonymous caller, or a session stored before sessions recorded a method.
	MethodUnknown Method = ""
	// MethodPassword is a session started by signing in with a local account's password.
	MethodPassword Method = "password"
	// MethodOIDC is a session started through the identity provider.
	MethodOIDC Method = "oidc"
	// MethodBasic is HTTP Basic credentials sent with every request.
	MethodBasic Method = "basic"
	// MethodProxy is a user header set by a trusted reverse proxy.
	MethodProxy Method = "proxy"
)

// Principal is who is making a request. The zero value is an anonymous caller.
type Principal struct {
	User          string
	Role          Role
	Authenticated bool
	Method        Method
}

// Anonymous is a caller who has not signed in.
var Anonymous = Principal{}

// Action is what a request wants to do.
type Action string

const (
	// ActionReadPublic covers feed XML, OPML, enclosures, artwork, and health. Anyone may do it.
	ActionReadPublic Action = "read_public"
	// ActionReadOwn covers reading a listener's own state, such as playback and subscriptions.
	ActionReadOwn Action = "read_own"
	// ActionWriteOwn covers changing a listener's own state.
	ActionWriteOwn Action = "write_own"
	// ActionAdminister covers every management read and write.
	ActionAdminister Action = "administer"
)

var (
	// ErrUnauthenticated means the action needs a signed-in user and the caller is anonymous (401).
	ErrUnauthenticated = errors.New("sign-in required")
	// ErrForbidden means the caller is signed in but their role does not allow the action (403).
	ErrForbidden = errors.New("not allowed for this account")
)

// Authorize is the only access check routes make. It returns nil when p may perform a,
// ErrUnauthenticated when a needs sign-in and p is anonymous, and ErrForbidden otherwise.
// Unknown actions are refused.
func Authorize(p Principal, a Action) error {
	if a == ActionReadPublic {
		return nil
	}
	required, known := requiredRole[a]
	if !known {
		if !p.Authenticated {
			return ErrUnauthenticated
		}
		return ErrForbidden
	}
	if !p.Authenticated {
		return ErrUnauthenticated
	}
	if !p.Role.atLeast(required) {
		return ErrForbidden
	}
	return nil
}

// requiredRole is the least role each signed-in action needs.
var requiredRole = map[Action]Role{
	ActionReadOwn:    RoleListener,
	ActionWriteOwn:   RoleListener,
	ActionAdminister: RoleAdministrator,
}

func (r Role) rank() int {
	switch r {
	case RoleAdministrator:
		return 2
	case RoleListener:
		return 1
	default:
		return 0
	}
}

func (r Role) atLeast(required Role) bool {
	return r.rank() >= required.rank() && r.rank() > 0
}

// GroupMapping maps identity-provider groups to roles. It is deployment configuration, read-only
// in the admin UI.
type GroupMapping struct {
	Administrators []string
	Listeners      []string
}

// RoleForGroups returns the role a user's groups grant. Administrator wins when a user is in both
// lists. A user in no listed group gets RoleNone: no access is the default.
func RoleForGroups(groups []string, mapping GroupMapping) Role {
	member := make(map[string]bool, len(groups))
	for _, g := range groups {
		member[g] = true
	}
	for _, g := range mapping.Administrators {
		if member[g] {
			return RoleAdministrator
		}
	}
	for _, g := range mapping.Listeners {
		if member[g] {
			return RoleListener
		}
	}
	return RoleNone
}
