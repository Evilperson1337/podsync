package feed

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ExecHook represents a single hook configuration that executes commands
// after specific lifecycle events (e.g., episode downloads).
//
// Example configuration:
//
//	[[feeds.ID1.post_episode_download]]
//	command = ["curl", "-X", "POST", "-d", "$EPISODE_TITLE", "webhook.example.com"]
//	timeout = 30
//
// Environment variables available to hooks:
//   - EPISODE_FILE: Path to downloaded file (e.g., "podcast-id/episode.mp3")
//   - FEED_NAME: The feed identifier
//   - EPISODE_TITLE: The episode title
//   - ERROR_MESSAGE: The sanitized download error, for on_episode_download_error hooks
//
// Hooks do not inherit the process environment. They receive only the variables listed above and
// a fixed safe allow-list of process variables: PATH, HOME, USERPROFILE, TMPDIR, TEMP, TMP,
// LANG, LC_ALL, LC_CTYPE, LC_MESSAGES, LANGUAGE, TZ, and the Windows essentials SystemRoot,
// ComSpec, PATHEXT, WINDIR, SYSTEMDRIVE, HOMEDRIVE, HOMEPATH, PSMODULEPATH and OS. API keys,
// tokens, passwords, cookies and every other process variable are withheld.
type ExecHook struct {
	// Name selects a command from the deployment's [[hooks.allow]] list. The configuration
	// loader fills Command, Shell and Timeout from that entry. The admin interface can only set
	// Name; a literal Command comes only from the configuration file.
	Name string `toml:"name" doc:"Name of a [[hooks.allow]] entry to run. The admin interface can only choose from that list."`

	// Command is the command and arguments to execute.
	// For single commands, use shell parsing: ["echo hello"]
	// For multiple args, pass directly: ["curl", "-X", "POST", "url"]
	Command []string `toml:"command" doc:"Command and arguments. A single string runs through a shell (see shell)."`

	// Shell enables explicit shell execution for single-string commands.
	// Supported values: "", "sh", "cmd", "powershell", "pwsh", "none". "none" forces direct
	// execution and never invokes a shell.
	Shell string `toml:"shell" doc:"Shell for single-string commands: \"sh\", \"cmd\", \"powershell\" or \"pwsh\"; \"none\" forces direct execution (default: the platform shell)."`

	// Timeout in seconds for command execution.
	// If 0 or unset, defaults to 60 seconds.
	Timeout int `toml:"timeout" doc:"Timeout in seconds."`
}

// safeProcessEnv lists the only process environment variables a hook inherits, in upper case.
// Everything else, especially PODSYNC_* secrets and other credentials, is withheld.
var safeProcessEnv = map[string]bool{
	"PATH":         true,
	"HOME":         true,
	"USERPROFILE":  true,
	"TMPDIR":       true,
	"TEMP":         true,
	"TMP":          true,
	"LANG":         true,
	"LC_ALL":       true,
	"LC_CTYPE":     true,
	"LC_MESSAGES":  true,
	"LANGUAGE":     true,
	"TZ":           true,
	"SYSTEMROOT":   true,
	"COMSPEC":      true,
	"PATHEXT":      true,
	"WINDIR":       true,
	"SYSTEMDRIVE":  true,
	"HOMEDRIVE":    true,
	"HOMEPATH":     true,
	"PSMODULEPATH": true,
	"OS":           true,
}

// hookEnvNames lists the documented variables Podsync supplies to a hook.
var hookEnvNames = map[string]bool{
	"EPISODE_FILE":  true,
	"FEED_NAME":     true,
	"EPISODE_TITLE": true,
	"ERROR_MESSAGE": true,
}

// hookEnvironment builds a hook's environment: the safe subset of the process environment,
// followed by the documented hook variables from env. Secret-looking process variables and
// undocumented hook variables are dropped.
func hookEnvironment(env []string) []string {
	result := make([]string, 0, len(safeProcessEnv)+len(env))
	for _, entry := range os.Environ() {
		name, _, ok := strings.Cut(entry, "=")
		if ok && safeProcessEnv[strings.ToUpper(name)] {
			result = append(result, entry)
		}
	}
	for _, entry := range env {
		name, _, ok := strings.Cut(entry, "=")
		if ok && hookEnvNames[name] {
			result = append(result, entry)
		}
	}
	return result
}

// EffectiveTimeout is the hook's timeout in seconds, defaulting to 60.
func (h *ExecHook) EffectiveTimeout() int {
	if h == nil || h.Timeout == 0 {
		return 60
	}
	return h.Timeout
}

// Mode reports how the hook executes: "direct" for a direct command, or "shell" when the command
// runs through a shell.
func (h *ExecHook) Mode() string {
	if h == nil || len(h.Command) == 0 {
		return "direct"
	}
	if len(h.Command) > 1 {
		return "direct"
	}
	shell := normalizeShell(h.Shell)
	command := strings.TrimSpace(h.Command[0])
	if shell == "none" || (shell == "" && !looksLikeShellCommand(command)) {
		return "direct"
	}
	return "shell"
}

// ValidateHookCommand checks the direct/shell policy shared by feed hooks and the [[hooks.allow]]
// list: a shell is recognized, and a multi-argument direct command cannot name one.
func ValidateHookCommand(command []string, shell string) error {
	if len(command) == 0 {
		return fmt.Errorf("hook command is empty")
	}
	normalized := normalizeShell(shell)
	switch normalized {
	case "", "none", "cmd", "powershell", "pwsh":
	case "sh":
		if runtime.GOOS == "windows" {
			return fmt.Errorf("hook shell %q is not supported on %s", shell, runtime.GOOS)
		}
	default:
		return fmt.Errorf("unsupported hook shell %q", shell)
	}
	if len(command) > 1 && normalized != "" && normalized != "none" {
		return fmt.Errorf("hook shell %q cannot be used with multi-argument direct command", shell)
	}
	return nil
}

// Invoke executes the hook command with the provided environment variables.
//
// The method handles nil hooks gracefully (returns nil) and validates that
// the command is not empty. Commands are executed with a timeout (default 60s)
// and receive only the safe process environment allow-list plus the documented hook variables.
//
// Single-element commands are executed via shell when a shell is configured or required, while
// multi-element commands are executed directly for better security.
//
// Returns an error if the command fails, times out, or returns a non-zero exit code.
// The error includes the combined stdout/stderr output for debugging.
func (h *ExecHook) Invoke(env []string) error {
	if h == nil {
		return nil
	}
	if len(h.Command) == 0 {
		return fmt.Errorf("hook command is empty")
	}

	timeout := h.EffectiveTimeout()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()

	cmd, err := h.buildCommand(ctx)
	if err != nil {
		return err
	}

	// Set up the explicit server-side environment policy.
	cmd.Env = hookEnvironment(env)
	// Bound how long a killed hook's children can keep its output pipes open.
	cmd.WaitDelay = 500 * time.Millisecond

	data, err := cmd.CombinedOutput()
	output := string(data)

	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("hook timed out after %d seconds", timeout)
	}
	if err != nil {
		return fmt.Errorf("hook execution failed: %v, output: %s", err, output)
	}

	return nil
}

func normalizeShell(shell string) string {
	return strings.ToLower(strings.TrimSpace(shell))
}

func (h *ExecHook) buildCommand(ctx context.Context) (*exec.Cmd, error) {
	if err := ValidateHookCommand(h.Command, h.Shell); err != nil {
		return nil, err
	}
	shell := normalizeShell(h.Shell)

	if len(h.Command) > 1 {
		return exec.CommandContext(ctx, h.Command[0], h.Command[1:]...), nil
	}

	command := strings.TrimSpace(h.Command[0])
	if shell == "none" || (shell == "" && !looksLikeShellCommand(command)) {
		return exec.CommandContext(ctx, command), nil
	}

	name, args, err := shellCommand(shell, command)
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, name, args...), nil
}

func looksLikeShellCommand(command string) bool {
	return strings.ContainsAny(command, "|&;<>()$`\"'*!?[]{}=") || strings.Contains(command, " ") || strings.Contains(command, "\t")
}

func shellCommand(shell, command string) (string, []string, error) {
	switch shell {
	case "none":
		return "", nil, fmt.Errorf("hook shell %q forces direct execution", shell)
	case "", "sh":
		if runtime.GOOS == "windows" {
			if shell == "sh" {
				return "", nil, fmt.Errorf("hook shell %q is not supported on %s", shell, runtime.GOOS)
			}
			return "cmd.exe", []string{"/C", command}, nil
		}
		return "/bin/sh", []string{"-c", command}, nil
	case "cmd":
		return "cmd.exe", []string{"/C", command}, nil
	case "powershell":
		return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", command}, nil
	case "pwsh":
		return "pwsh", []string{"-NoProfile", "-NonInteractive", "-Command", command}, nil
	default:
		return "", nil, fmt.Errorf("unsupported hook shell %q", shell)
	}
}
