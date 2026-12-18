// Package recovery creates encrypted management backups and rehearses restores in isolation.
package recovery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"
)

// Config is deployment-owned. The identity file's contents never enter the management store.
type Config struct {
	Directory    string `toml:"directory" doc:"Private directory for encrypted backups and isolated restore rehearsals. Empty disables the vault."`
	Recipient    string `toml:"recipient" doc:"Operator's age X25519 public recipient (age1...). Keep the corresponding private key outside Podsync's databases and media."`
	IdentityFile string `toml:"identity_file" doc:"Optional external age X25519 private-key file used only for restore rehearsals. Never included in a backup."`
}

// Validate checks the keys and keeps the vault and identity file out of media storage, and the
// management database out of the vault.
func (c Config) Validate(mediaRoot, managementPath string) error {
	if c.Directory == "" {
		if c.Recipient != "" || c.IdentityFile != "" {
			return fmt.Errorf("recovery.directory is required when recovery keys are configured")
		}
		return nil
	}
	if _, err := age.ParseX25519Recipient(c.Recipient); err != nil {
		return fmt.Errorf("recovery.recipient must be an age X25519 public recipient")
	}
	for _, pair := range [][2]string{{c.Directory, mediaRoot}, {c.IdentityFile, mediaRoot}, {c.IdentityFile, c.Directory}} {
		if pair[0] == "" || pair[1] == "" {
			continue
		}
		if containsPath(pair[1], pair[0]) {
			return fmt.Errorf("recovery directory and identity must be outside media storage; the identity must also be outside the vault")
		}
	}
	if managementPath != "" && containsPath(c.Directory, managementPath) {
		return fmt.Errorf("management database must be outside the recovery directory")
	}
	return nil
}

func containsPath(root, path string) bool {
	resolve := func(path string) string {
		absolute, _ := filepath.Abs(path)
		suffix := ""
		candidate := absolute
		for {
			if actual, err := filepath.EvalSymlinks(candidate); err == nil {
				return filepath.Join(actual, suffix)
			}
			parent := filepath.Dir(candidate)
			if parent == candidate {
				break
			}
			suffix = filepath.Join(filepath.Base(candidate), suffix)
			candidate = parent
		}
		return absolute
	}
	relative, err := filepath.Rel(resolve(root), resolve(path))
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}
