package main

import (
	"regexp"
	"strconv"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/configschema"
)

// HooksConfig is the [hooks] TOML section: the commands a feed may select by name. Feeds choose
// from this list, and the admin UI can only choose from it. The UI cannot add a command.
type HooksConfig struct {
	Allowed []AllowedHook `toml:"allow" doc:"Commands a feed may run by name. The admin interface can only select from this list."`
}

// AllowedHook is one [[hooks.allow]] entry.
type AllowedHook struct {
	Name    string   `toml:"name" doc:"Identifier a feed uses to select this command. Lowercase letters, digits, dashes, and underscores."`
	Command []string `toml:"command" doc:"Command and arguments. Run directly unless shell is set."`
	Shell   string   `toml:"shell" doc:"Shell for single-string commands: sh, cmd, powershell, or pwsh."`
	Timeout int      `toml:"timeout" doc:"Timeout in seconds."`
}

var allowedHookName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// validateAllowedHooks checks each allow-list entry: a unique, well-formed name, and the same
// command and shell rules as a feed hook.
func validateAllowedHooks(hooks HooksConfig) error {
	var result *multierror.Error
	seen := make(map[string]bool, len(hooks.Allowed))
	for idx, hook := range hooks.Allowed {
		at := func(err error, key string) error {
			return configschema.NewFieldError(err, "hooks", "allow", strconv.Itoa(idx), key)
		}
		switch {
		case !allowedHookName.MatchString(hook.Name):
			result = multierror.Append(result, at(errors.Errorf("hooks.allow[%d] name %q must use lowercase letters, digits, dashes, or underscores", idx, hook.Name), "name"))
		case seen[hook.Name]:
			result = multierror.Append(result, at(errors.Errorf("hooks.allow name %q is defined more than once", hook.Name), "name"))
		}
		seen[hook.Name] = true

		if len(hook.Command) == 0 {
			result = multierror.Append(result, at(errors.Errorf("hooks.allow[%d] %q must define command", idx, hook.Name), "command"))
		}
		if hook.Timeout < 0 {
			result = multierror.Append(result, at(errors.Errorf("hooks.allow[%d] %q timeout must be non-negative", idx, hook.Name), "timeout"))
		}
		if err := checkHookShell(hook.Shell); err != nil {
			result = multierror.Append(result, at(errors.Errorf("hooks.allow[%d] %q %s", idx, hook.Name, err.Error()), "shell"))
		}
	}
	return result.ErrorOrNil()
}
