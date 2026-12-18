package feed

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExecuteHook_WriteEnvToFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	// Create a temporary file
	tempDir := t.TempDir()
	tempFile := filepath.Join(tempDir, "env_output.txt")

	hook := &ExecHook{
		Command: []string{"sh", "-c", "printenv | grep '^EPISODE_TITLE=' > " + tempFile},
		Timeout: 5,
	}

	env := []string{
		"EPISODE_TITLE=test-value",
	}

	err := hook.Invoke(env)
	require.NoError(t, err)

	// Read the file and verify contents
	content, err := os.ReadFile(tempFile)
	require.NoError(t, err)

	output := string(content)
	assert.Contains(t, output, "EPISODE_TITLE=test-value")
}

// TestExecuteHook_WithholdsProcessSecretsAndKeepsSafePath proves the server-side environment
// policy: a hook receives the documented hook variables and the safe process allow-list, but no
// PODSYNC_* secret or other credential from Podsync's process environment.
func TestExecuteHook_WithholdsProcessSecretsAndKeepsSafePath(t *testing.T) {
	tempDir := t.TempDir()
	tempFile := filepath.Join(tempDir, "env_dump.txt")
	t.Setenv("PODSYNC_YOUTUBE_API_KEY", "synthetic-process-key")
	t.Setenv("PODSYNC_ADMIN_PASSWORD", "synthetic-process-password")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "synthetic-aws-secret")
	t.Setenv("MY_COOKIE", "session=synthetic-cookie")
	t.Setenv("TZ", "UTC")

	hook := &ExecHook{
		Command: []string{os.Args[0], "-test.run=TestHookHelperProcess", "--", "envdump:" + tempFile},
		Timeout: 5,
	}
	err := hook.Invoke([]string{
		"EPISODE_TITLE=Visible Title",
		"FEED_NAME=show",
		"PODSYNC_YOUTUBE_API_KEY=synthetic-caller-key",
		"TEST_VAR=not-a-hook-variable",
	})
	require.NoError(t, err)

	content, err := os.ReadFile(tempFile)
	require.NoError(t, err)
	output := string(content)
	assert.Contains(t, output, "EPISODE_TITLE=Visible Title")
	assert.Contains(t, output, "FEED_NAME=show")
	assert.Contains(t, output, "TZ=UTC")
	assert.Contains(t, strings.ToUpper(output), "PATH=", "safe process PATH is inherited")
	for _, secret := range []string{
		"synthetic-process-key", "synthetic-process-password", "synthetic-aws-secret", "synthetic-cookie",
		"synthetic-caller-key", "PODSYNC_YOUTUBE_API_KEY=", "PODSYNC_ADMIN_PASSWORD=", "AWS_SECRET_ACCESS_KEY=",
		"MY_COOKIE=", "TEST_VAR=",
	} {
		assert.NotContains(t, output, secret)
	}
}

func TestExecuteHook_TimeoutStopsLongHook(t *testing.T) {
	hook := &ExecHook{
		Command: []string{os.Args[0], "-test.run=TestHookHelperProcess", "--", "sleep:30"},
		Timeout: 1,
	}
	started := time.Now()
	err := hook.Invoke(nil)
	elapsed := time.Since(started)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "hook timed out after 1 seconds")
	assert.Less(t, elapsed, 5*time.Second, "the timeout stops the hook promptly")
}

func TestHookModeAndCommandPolicy(t *testing.T) {
	assert.Equal(t, "direct", (&ExecHook{Command: []string{"echo", "hi"}}).Mode())
	assert.Equal(t, "shell", (&ExecHook{Command: []string{"echo hi"}}).Mode())
	assert.Equal(t, "shell", (&ExecHook{Command: []string{"echo hi"}, Shell: "sh"}).Mode())
	assert.Equal(t, "direct", (&ExecHook{Command: []string{"echo hi"}, Shell: "none"}).Mode(), "none forces direct execution")
	assert.Equal(t, "direct", (&ExecHook{Command: []string{"echo hi; touch x"}, Shell: " NONE "}).Mode(), "none is case-insensitive")
	if runtime.GOOS != "windows" {
		assert.NoError(t, ValidateHookCommand([]string{"echo hi"}, "sh"))
	}
	assert.NoError(t, ValidateHookCommand([]string{"echo", "hi"}, "none"))
	assert.NoError(t, ValidateHookCommand([]string{"echo hi"}, "none"))
	assert.ErrorContains(t, ValidateHookCommand([]string{"echo", "hi"}, "sh"), "multi-argument direct command")
	assert.ErrorContains(t, ValidateHookCommand([]string{"echo hi"}, "zsh"), "unsupported hook shell")
	assert.ErrorContains(t, (&ExecHook{Command: []string{"sh", "-c", "true"}, Shell: "sh"}).Invoke(nil), "multi-argument direct command")
}

// SEC-05: shell = "none" must force direct execution. A single-string command with shell syntax
// must not reach sh or cmd.exe, so a shell side effect never happens and Mode reports direct.
func TestHookShellNoneNeverRunsAShell(t *testing.T) {
	tempDir := t.TempDir()
	marker := filepath.Join(tempDir, "shell-side-effect.txt")
	hook := &ExecHook{
		Command: []string{fmt.Sprintf("echo hacked > %s", marker)},
		Shell:   "none",
		Timeout: 5,
	}
	assert.Equal(t, "direct", hook.Mode())
	assert.Error(t, hook.Invoke(nil), "the shell-like single string fails as a direct executable")
	_, err := os.Stat(marker)
	assert.True(t, os.IsNotExist(err), "no shell ran, so no file was created")

	// Multi-argument direct commands remain valid with shell = "none".
	direct := &ExecHook{
		Command: []string{os.Args[0], "-test.run=TestHookHelperProcess", "--", "stdout:direct-ok"},
		Shell:   "none",
		Timeout: 5,
	}
	assert.Equal(t, "direct", direct.Mode())
	assert.NoError(t, direct.Invoke(nil))
}

func TestExecuteHook_CornerCases(t *testing.T) {
	tests := []struct {
		name        string
		hook        *ExecHook
		env         []string
		expectError bool
		errorMsg    string
	}{
		{
			name:        "nil hook",
			hook:        nil,
			env:         []string{"EPISODE_TITLE=value"},
			expectError: false,
		},
		{
			name: "empty command",
			hook: &ExecHook{
				Command: []string{},
			},
			env:         []string{"EPISODE_TITLE=value"},
			expectError: true,
			errorMsg:    "hook command is empty",
		},
		{
			name: "invalid command",
			hook: &ExecHook{
				Command: []string{"nonexistentcommand12345"},
			},
			env:         []string{"EPISODE_TITLE=value"},
			expectError: true,
			errorMsg:    "hook execution failed",
		},
		{
			name: "successful command",
			hook: &ExecHook{
				Command: []string{os.Args[0], "-test.run=TestHookHelperProcess", "--", "stdout:test"},
			},
			env:         []string{"EPISODE_TITLE=value"},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.hook.Invoke(tt.env)

			if tt.expectError {
				require.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestExecuteHook_DirectInvocationCrossPlatform(t *testing.T) {
	tempDir := t.TempDir()
	tempFile := filepath.Join(tempDir, "env_output.txt")
	hook := &ExecHook{
		Command: []string{os.Args[0], "-test.run=TestHookHelperProcess", "--", tempFile},
		Timeout: 5,
	}

	require.NoError(t, hook.Invoke([]string{"EPISODE_TITLE=test-value"}))

	content, err := os.ReadFile(tempFile)
	require.NoError(t, err)
	assert.Contains(t, string(content), "test-value")
}

func TestHookHelperProcess(t *testing.T) {
	args := os.Args
	sep := -1
	for i, arg := range args {
		if arg == "--" {
			sep = i
			break
		}
	}
	if sep == -1 || sep+1 >= len(args) {
		return
	}
	target := args[sep+1]
	if strings.HasPrefix(target, "stdout:") {
		fmt.Fprint(os.Stdout, strings.TrimPrefix(target, "stdout:"))
		os.Exit(0)
	}
	if strings.HasPrefix(target, "envdump:") {
		path := strings.TrimPrefix(target, "envdump:")
		if err := os.WriteFile(path, []byte(strings.Join(os.Environ(), "\n")), 0644); err != nil {
			fmt.Fprint(os.Stderr, err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	if strings.HasPrefix(target, "sleep:") {
		seconds, err := strconv.Atoi(strings.TrimPrefix(target, "sleep:"))
		if err != nil {
			os.Exit(2)
		}
		time.Sleep(time.Duration(seconds) * time.Second)
		os.Exit(0)
	}
	if err := os.WriteFile(target, []byte(os.Getenv("EPISODE_TITLE")), 0644); err != nil {
		fmt.Fprint(os.Stderr, err.Error())
		os.Exit(1)
	}
	os.Exit(0)
}

func TestExecuteHook_CurlWebhook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires curl and sh")
	}
	// Create a local test server to avoid external dependencies
	receivedData := ""
	receivedHeaders := make(map[string]string)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Capture the request data for verification
		body, err := io.ReadAll(r.Body)
		if err == nil {
			receivedData = string(body)
		}
		receivedHeaders["Content-Type"] = r.Header.Get("Content-Type")
		receivedHeaders["User-Agent"] = r.Header.Get("User-Agent")

		// Return a simple response
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, `{"status": "ok"}`)
	}))
	defer server.Close()

	// Use the local test server URL instead of external httpbin.org
	hook := &ExecHook{
		Command: []string{fmt.Sprintf("curl -s -X POST -d \"$EPISODE_TITLE\" %s", server.URL)},
		Timeout: 10,
	}

	env := []string{
		"EPISODE_TITLE=Test Episode for Webhook",
		"FEED_NAME=test-podcast",
		"EPISODE_FILE=test-podcast/episode001.mp3",
	}

	err := hook.Invoke(env)
	assert.NoError(t, err, "Curl webhook should execute successfully")

	// Verify that the request was actually made and data was received
	assert.Equal(t, "Test Episode for Webhook", receivedData, "Server should receive the episode title")
	assert.Contains(t, receivedHeaders["User-Agent"], "curl", "Request should be made by curl")
}
