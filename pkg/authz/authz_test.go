package authz

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAuthorize(t *testing.T) {
	admin := Principal{User: "ada", Role: RoleAdministrator, Authenticated: true}
	listener := Principal{User: "lin", Role: RoleListener, Authenticated: true}
	noRole := Principal{User: "nob", Role: RoleNone, Authenticated: true}

	cases := []struct {
		name   string
		who    Principal
		action Action
		want   error
	}{
		{"anyone reads public", Anonymous, ActionReadPublic, nil},
		{"no role reads public", noRole, ActionReadPublic, nil},
		{"anonymous cannot read own state", Anonymous, ActionReadOwn, ErrUnauthenticated},
		{"anonymous cannot administer", Anonymous, ActionAdminister, ErrUnauthenticated},
		{"listener reads own state", listener, ActionReadOwn, nil},
		{"listener writes own state", listener, ActionWriteOwn, nil},
		{"listener cannot administer", listener, ActionAdminister, ErrForbidden},
		{"admin administers", admin, ActionAdminister, nil},
		{"admin may use own-state actions", admin, ActionWriteOwn, nil},
		{"no role gets nothing signed in", noRole, ActionReadOwn, ErrForbidden},
		{"no role cannot administer", noRole, ActionAdminister, ErrForbidden},
		{"unknown action refused when signed in", admin, Action("delete_everything"), ErrForbidden},
		{"unknown action needs sign-in when anonymous", Anonymous, Action("delete_everything"), ErrUnauthenticated},
		{"a role without authentication is anonymous", Principal{Role: RoleAdministrator}, ActionAdminister, ErrUnauthenticated},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, Authorize(c.who, c.action), c.name)
	}
}

func TestRoleForGroups(t *testing.T) {
	mapping := GroupMapping{Administrators: []string{"podsync-admins"}, Listeners: []string{"podsync-listeners", "family"}}

	assert.Equal(t, RoleAdministrator, RoleForGroups([]string{"staff", "podsync-admins"}, mapping))
	assert.Equal(t, RoleListener, RoleForGroups([]string{"family"}, mapping))
	assert.Equal(t, RoleAdministrator, RoleForGroups([]string{"family", "podsync-admins"}, mapping), "administrator wins")
	assert.Equal(t, RoleNone, RoleForGroups([]string{"staff"}, mapping), "no matching group, no role")
	assert.Equal(t, RoleNone, RoleForGroups(nil, mapping))
	assert.Equal(t, RoleNone, RoleForGroups([]string{"podsync-admins"}, GroupMapping{}), "an empty mapping grants nothing")
}
