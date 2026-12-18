// Package redact removes secrets from text and command arguments before Podsync stores or shows
// them: URL queries and credentials, header values, bearer tokens and secret-like key/value pairs.
package redact

import (
	"regexp"
	"strings"
)

var (
	urlUserInfo  = regexp.MustCompile(`(?i)\b(https?://)[^/\s"'@]+@`)
	urlQuery     = regexp.MustCompile(`(?i)\b(https?://[^\s"'?]+)\?[^\s"']*`)
	headerSecret = regexp.MustCompile(`(?i)\b(authorization|proxy-authorization|cookie|set-cookie)\s*:\s*[^\r\n]+`)
	bearerToken  = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/\-=]+`)
	secretPair   = regexp.MustCompile(`(?i)\b(api[_-]?key|access[_-]?token|refresh[_-]?token|id[_-]?token|client[_-]?secret|secret|password|passwd|pwd|token|cookies?|key)(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&"']+)`)
	secretFlag   = regexp.MustCompile(`(?i)(password|passwd|pwd|token|secret|api[_-]?key|cookie|credential|auth|username)`)
)

// Text returns text with URL queries, URL credentials, secret header values, bearer tokens and
// secret-like key/value pairs replaced by placeholders.
func Text(text string) string {
	text = urlUserInfo.ReplaceAllString(text, "$1***@")
	text = urlQuery.ReplaceAllString(text, "$1?…")
	text = headerSecret.ReplaceAllString(text, "$1: ***")
	text = bearerToken.ReplaceAllString(text, "$1 ***")
	text = secretPair.ReplaceAllString(text, "$1$2***")
	return text
}

// Arguments returns a redacted copy of command arguments. URLs lose their queries and
// credentials, secret-like flags mask their value (both "--flag=value" and "--flag value"), and
// header or key/value text is redacted.
func Arguments(args []string) []string {
	result := make([]string, len(args))
	maskNext := false
	for i, arg := range args {
		if maskNext {
			result[i] = "***"
			maskNext = false
			continue
		}
		if strings.HasPrefix(arg, "-") {
			flag, value, hasValue := strings.Cut(arg, "=")
			name := strings.TrimLeft(flag, "-")
			if secretFlag.MatchString(strings.ReplaceAll(name, "_", "-")) {
				if hasValue {
					result[i] = flag + "=***"
				} else {
					result[i] = arg
					maskNext = true
				}
				continue
			}
			if hasValue {
				result[i] = flag + "=" + Text(value)
				continue
			}
		}
		result[i] = Text(arg)
	}
	return result
}
