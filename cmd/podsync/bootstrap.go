package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/crypto/bcrypt"
)

// starterConfig is written by --init and on first run when no configuration file exists.
//
//go:embed starter_config.toml
var starterConfig []byte

//go:embed starter_config.yaml
var starterConfigYAML []byte

// starterConfigJSON is the JSON starter. JSON has no comments, so it is kept minimal; see
// config.toml.example for every option (JSON uses the same keys and nesting).
var starterConfigJSON = []byte(`{
  "server": {
    "port": 8080
  },
  "storage": {
    "type": "local"
  },
  "tokens": {},
  "feeds": {}
}
`)

// starterConfigFor returns the starter configuration in the format matching path.
func starterConfigFor(path string) []byte {
	switch configFormatFor(path) {
	case configFormatYAML:
		return starterConfigYAML
	case configFormatJSON:
		return starterConfigJSON
	default:
		return starterConfig
	}
}

// writeStarterConfig creates the commented starter configuration at path, for --init.
func writeStarterConfig(path string) error {
	return writeNewConfigFile(path, starterConfigFor(path), 0644)
}

// writeFirstRunConfig creates the configuration for a first launch: only an admin interface on
// localhost, protected by a random temporary password, which it returns. Every other option has a
// working default and is configured from the admin interface's editor. The file is 0600 because
// it holds the password hash.
func writeFirstRunConfig(path string) (string, error) {
	password, err := newTemporaryPassword()
	if err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", errors.Wrap(err, "failed to generate temporary admin password")
	}
	data, err := firstRunConfigData(path, string(hash))
	if err != nil {
		return "", err
	}
	if err := writeNewConfigFile(path, data, 0600); err != nil {
		return "", err
	}
	return password, nil
}

const firstRunHeader = `Podsync configuration, created on first run.

Only the admin interface is set up here: sign in to it to add feeds and configure everything
else. Every other option has a working default. See config.toml.example for all options.`

// firstRunConfigData renders the first-run configuration in the format matching path.
func firstRunConfigData(path, passwordHash string) ([]byte, error) {
	comment := "# " + strings.ReplaceAll(firstRunHeader, "\n", "\n# ")
	comment = strings.ReplaceAll(comment, "# \n", "#\n")
	switch configFormatFor(path) {
	case configFormatYAML:
		return []byte(fmt.Sprintf("%s\n\nadmin:\n  enabled: true\n  bind_address: 127.0.0.1\n  auth: password\n  password_hash: %q\n", comment, passwordHash)), nil
	case configFormatJSON:
		data, err := json.MarshalIndent(map[string]interface{}{"admin": map[string]interface{}{
			"enabled": true, "bind_address": "127.0.0.1", "auth": "password", "password_hash": passwordHash,
		}}, "", "  ")
		if err != nil {
			return nil, errors.Wrap(err, "failed to render first-run configuration")
		}
		return append(data, '\n'), nil
	default:
		return []byte(fmt.Sprintf("%s\n\n[admin]\nenabled = true\nbind_address = \"127.0.0.1\"\nauth = \"password\"\npassword_hash = %q\n", comment, passwordHash)), nil
	}
}

// newTemporaryPassword returns a random 32-character hex password.
func newTemporaryPassword() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", errors.Wrap(err, "failed to generate temporary admin password")
	}
	return fmt.Sprintf("%x", b), nil
}

// writeNewConfigFile creates path with data. It never overwrites an existing file, and it does not
// create missing parent directories: a missing directory usually means a mistyped path or a volume
// that is not mounted.
func writeNewConfigFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil {
		return errors.Wrapf(err, "directory %s is not accessible", dir)
	}
	if !info.IsDir() {
		return errors.Errorf("%s is not a directory", dir)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		if os.IsExist(err) {
			return errors.Errorf("%s already exists; refusing to overwrite it", path)
		}
		return errors.Wrapf(err, "failed to create %s", path)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return errors.Wrapf(err, "failed to write %s", path)
	}
	return file.Close()
}

// defaultConfigPath is the --config default.
const defaultConfigPath = "config.toml"

// resolveConfigPath lets YAML and JSON users rely on the default path: when path is the default
// config.toml and it does not exist, the first of config.yaml, config.yml or config.json found in
// the same directory is used instead. Any other path is returned unchanged.
func resolveConfigPath(path string) string {
	if filepath.Base(path) != defaultConfigPath {
		return path
	}
	if _, err := os.Stat(path); err == nil {
		return path
	}
	dir := filepath.Dir(path)
	for _, name := range []string{"config.yaml", "config.yml", "config.json"} {
		candidate := filepath.Join(dir, name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return path
}

// missingConfigHelp explains how to provide a configuration file.
func missingConfigHelp(path string) string {
	return fmt.Sprintf(`no configuration file found at %s

To get started, either:
  - create a starter configuration:  podsync --init --config %s
  - point Podsync at an existing file: --config /path/to/config.toml (or PODSYNC_CONFIG_PATH)
  - in Docker, mount your file:        -v /path/to/config.toml:/app/config.toml

Configuration files can be TOML, YAML (.yaml/.yml) or JSON (.json).`, path, path)
}

// absPath returns an absolute form of path for messages, falling back to path itself.
func absPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}
