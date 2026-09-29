package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/services/admin"
)

// TestWriteFirstRunConfigIsMinimal locks in that a first launch writes only what is needed to reach
// the admin interface; everything else keeps its default until the user configures it there.
func TestWriteFirstRunConfigIsMinimal(t *testing.T) {
	t.Setenv("PODSYNC_SIGNATURES_DIR", "")
	path := filepath.Join(t.TempDir(), "config.toml")

	password, err := writeFirstRunConfig(path)
	require.NoError(t, err)
	require.Len(t, password, 32)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var tables []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			tables = append(tables, strings.TrimSpace(line))
		}
	}
	assert.Equal(t, []string{"[admin]"}, tables, "the first-run file configures nothing but the admin interface")
	assert.NotContains(t, string(data), password, "only the hash is stored")

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "the file holds the admin password hash")
	}

	cfg, err := LoadConfig(path)
	require.NoError(t, err)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(cfg.Admin.PasswordHash), []byte(password)))
	assert.Equal(t, "admin", cfg.Admin.Username)
	assert.Equal(t, admin.DefaultPort, cfg.Admin.Port)
	assert.Empty(t, cfg.Downloader.CustomBinary, "yt-dlp is found on PATH; forcing a binary would also disable self_update")

	_, err = writeFirstRunConfig(path)
	assert.ErrorContains(t, err, "refusing to overwrite", "an existing configuration is never replaced")
}

func TestPrintFirstRunInstructions(t *testing.T) {
	var out strings.Builder
	printFirstRunInstructions(&out, "/app/config.toml", admin.Config{BindAddress: "127.0.0.1", Port: 8081, Username: "admin"}, "0123456789abcdef")

	assert.Contains(t, out.String(), "/app/config.toml")
	assert.Contains(t, out.String(), "http://127.0.0.1:8081/")
	assert.Contains(t, out.String(), "admin")
	assert.Contains(t, out.String(), "0123456789abcdef")
}

func TestAdminURL(t *testing.T) {
	tests := []struct {
		bind string
		port int
		want string
	}{
		{"127.0.0.1", 8081, "http://127.0.0.1:8081/"},
		{"", 8081, "http://localhost:8081/"},
		{"*", 9000, "http://localhost:9000/"},
		{"0.0.0.0", 8081, "http://localhost:8081/"},
		{"::1", 8081, "http://[::1]:8081/"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, adminURL(admin.Config{BindAddress: tt.bind, Port: tt.port}), "bind %q", tt.bind)
	}
}

// TestFirstRunAdminBindAddressCanBeOverridden backs the documented Docker recipe: inside a
// container, 127.0.0.1 is unreachable from the host, so PODSYNC__ADMIN__BIND_ADDRESS must win over
// the value the first-run file writes.
func TestFirstRunAdminBindAddressCanBeOverridden(t *testing.T) {
	t.Setenv("PODSYNC_SIGNATURES_DIR", "")
	t.Setenv("PODSYNC__ADMIN__BIND_ADDRESS", "*")
	path := filepath.Join(t.TempDir(), "config.toml")
	_, err := writeFirstRunConfig(path)
	require.NoError(t, err)

	cfg, err := LoadConfig(path)
	require.NoError(t, err)
	assert.Equal(t, "*", cfg.Admin.BindAddress)
	assert.Equal(t, "http://localhost:8081/", adminURL(cfg.Admin))
}
