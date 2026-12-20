package feed

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var extensionToken = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// ValidateID checks that a feed ID is a safe single path component: it cannot be empty, a
// traversal segment, an absolute or drive-qualified path, or contain separators, control
// characters or leading/trailing dots and whitespace.
func ValidateID(id string) error {
	if id == "" {
		return fmt.Errorf("feed ID must not be empty")
	}
	if id == "." || id == ".." || strings.Contains(id, "..") {
		return fmt.Errorf("feed ID %q must not contain a traversal segment", id)
	}
	if strings.HasPrefix(id, ".") || strings.HasSuffix(id, ".") {
		return fmt.Errorf("feed ID %q must not start or end with a dot", id)
	}
	if strings.TrimSpace(id) != id {
		return fmt.Errorf("feed ID %q must not start or end with whitespace", id)
	}
	for _, r := range id {
		switch {
		case r == '/' || r == '\\':
			return fmt.Errorf("feed ID %q must not contain a path separator", id)
		case r == 0 || r < 0x20 || r == 0x7f || unicode.IsControl(r):
			return fmt.Errorf("feed ID %q must not contain control characters", id)
		case strings.ContainsRune(`<>:"|?*`, r):
			return fmt.Errorf("feed ID %q contains a character that is not safe in a path component", id)
		}
	}
	return nil
}

// ValidateExtension checks custom_format.extension as a simple file extension token: letters and
// digits only, no dot, separators or traversal.
func ValidateExtension(extension string) error {
	if extension == "" {
		return fmt.Errorf("custom_format.extension must not be empty")
	}
	if !extensionToken.MatchString(extension) {
		return fmt.Errorf("custom_format.extension must contain only letters and digits")
	}
	return nil
}
