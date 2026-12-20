package main

import (
	"strings"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/configschema"
)

// AccessConfig is the [access] TOML section: which identity-provider groups get which role. It is
// deployment configuration, read-only in the admin UI. A user in no listed group gets no role.
type AccessConfig struct {
	AdministratorGroups []string `toml:"administrator_groups" doc:"Identity-provider groups whose members are administrators."`
	ListenerGroups      []string `toml:"listener_groups" doc:"Identity-provider groups whose members are listeners. Administrator wins for a user in both."`
}

// Mapping returns the group mapping for authz.RoleForGroups.
func (c AccessConfig) Mapping() authz.GroupMapping {
	return authz.GroupMapping{Administrators: c.AdministratorGroups, Listeners: c.ListenerGroups}
}

func validateAccess(c AccessConfig) error {
	var result *multierror.Error
	check := func(key string, groups []string) {
		for _, group := range groups {
			if strings.TrimSpace(group) == "" {
				result = multierror.Append(result, configschema.NewFieldError(errors.Errorf("access.%s has an empty group name", key), "access", key))
				return
			}
		}
	}
	check("administrator_groups", c.AdministratorGroups)
	check("listener_groups", c.ListenerGroups)
	return result.ErrorOrNil()
}
