package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/services/admin"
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
	Shell   string   `toml:"shell" doc:"Shell for single-string commands: sh, cmd, powershell, pwsh, or none to force direct execution."`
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
		if err := checkHookCommand(hook.Command, hook.Shell); err != nil {
			result = multierror.Append(result, at(errors.Errorf("hooks.allow[%d] %q %s", idx, hook.Name, err.Error()), "shell"))
		}
	}
	return result.ErrorOrNil()
}

// lookup returns the allow-list entry with this name.
func (h HooksConfig) lookup(name string) (AllowedHook, bool) {
	for _, hook := range h.Allowed {
		if hook.Name == name {
			return hook, true
		}
	}
	return AllowedHook{}, false
}

// hookLists are the feed options that hold hooks.
var hookLists = []string{"post_episode_download", "on_episode_download_error"}

// hookCommandEdits enforces the allow-list on writes from the admin interface. A hook there names
// an [[hooks.allow]] entry (the loader refuses a name that is not on the list). A hook with a
// literal command is accepted only when the same feed and list already hold exactly that hook,
// so commands written in the configuration file survive an edit but the interface can never add
// or change one.
func hookCommandEdits(before, after map[string]interface{}) []admin.ValidationIssue {
	var issues []admin.ValidationIssue
	feeds, _ := after["feeds"].(map[string]interface{})
	oldFeeds, _ := before["feeds"].(map[string]interface{})
	for id, value := range feeds {
		table, _ := value.(map[string]interface{})
		oldTable, _ := oldFeeds[id].(map[string]interface{})
		for _, list := range hookLists {
			existing := map[string]bool{}
			for _, entry := range hookEntries(oldTable[list]) {
				existing[literalHook(entry)] = true
			}
			for idx, entry := range hookEntries(table[list]) {
				key := literalHook(entry)
				if key == "" || existing[key] {
					continue
				}
				issues = append(issues, admin.Issue(fmt.Sprintf("feeds.%s.%s[%d]: choose a hook from the [[hooks.allow]] list. "+
					"A command can only be added in the configuration file.", id, list, idx), "feeds", id, list, strconv.Itoa(idx), "command"))
			}
		}
	}
	return issues
}

func hookEntries(value interface{}) []map[string]interface{} {
	var entries []map[string]interface{}
	switch list := value.(type) {
	case []interface{}:
		for _, item := range list {
			if entry, ok := item.(map[string]interface{}); ok {
				entries = append(entries, entry)
			}
		}
	case []map[string]interface{}:
		entries = list
	}
	return entries
}

// literalHook is a comparable form of a hook that sets a command, or "" for one that only names
// an allow-list entry. A one-string command reads the same as a one-item list.
func literalHook(entry map[string]interface{}) string {
	command, ok := entry["command"]
	if !ok {
		return ""
	}
	if text, isText := command.(string); isText {
		command = []interface{}{text}
	}
	key, _ := json.Marshal([]interface{}{entry["name"], command, fmt.Sprint(entry["shell"]), fmt.Sprint(entry["timeout"])})
	return string(key)
}

// limitHookSchema makes each feed hook's name a choice of the allow-list's names in the schema
// the admin interface is served, so a schema-driven editor offers nothing else. The empty choice
// is kept for an entry that is still being filled in.
func limitHookSchema(schema *configschema.Schema, hooks HooksConfig) {
	names := make([]string, 1, 1+len(hooks.Allowed))
	for _, hook := range hooks.Allowed {
		names = append(names, hook.Name)
	}
	feeds := schema.Properties["feeds"]
	if feeds == nil || feeds.AdditionalProperties == nil {
		return
	}
	for _, list := range hookLists {
		if option := feeds.AdditionalProperties.Properties[list]; option != nil && option.Items != nil {
			if name := option.Items.Properties["name"]; name != nil {
				name.Enum = names
			}
		}
	}
}
