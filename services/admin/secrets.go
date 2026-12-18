package admin

import (
	"sort"
	"strconv"
	"strings"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/configschema"
)

// SecretPlaceholder replaces secret values (API tokens, the password hash) in documents sent to
// the browser. When a document comes back, each placeholder is swapped for the value currently in
// the configuration file, so secrets are never exposed but stay unchanged unless replaced.
const SecretPlaceholder = "__podsync_secret_unchanged__"

// MaskSecrets returns a copy of value with every secret replaced by SecretPlaceholder.
func MaskSecrets(value interface{}, schema *configschema.Schema) interface{} {
	switch v := value.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for key, item := range v {
			child := schema.Child(key)
			if child != nil && child.Secret && !isMap(item) {
				out[key] = SecretPlaceholder
				continue
			}
			out[key] = MaskSecrets(item, child)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, item := range v {
			out[i] = MaskSecrets(item, schema.Item())
		}
		return out
	default:
		return v
	}
}

// RestoreSecrets replaces placeholders in a submitted document with the values at the same path in
// the current document. A placeholder with no current value is an error: the secret was never set,
// so there is nothing to keep.
func RestoreSecrets(submitted, current interface{}, path []string) (interface{}, error) {
	switch v := submitted.(type) {
	case string:
		if v != SecretPlaceholder {
			return v, nil
		}
		if current == nil {
			return nil, errors.Errorf("%s: no existing secret to keep; enter a value or remove it", strings.Join(path, "."))
		}
		return current, nil
	case map[string]interface{}:
		currentMap, _ := current.(map[string]interface{})
		out := make(map[string]interface{}, len(v))
		for key, item := range v {
			restored, err := RestoreSecrets(item, lookupKey(currentMap, key), append(path, key))
			if err != nil {
				return nil, err
			}
			out[key] = restored
		}
		return out, nil
	case []interface{}:
		currentList, _ := current.([]interface{})
		out := make([]interface{}, len(v))
		for i, item := range v {
			var currentItem interface{}
			if i < len(currentList) {
				currentItem = currentList[i]
			}
			restored, err := RestoreSecrets(item, currentItem, append(path, "["+strconv.Itoa(i)+"]"))
			if err != nil {
				return nil, err
			}
			out[i] = restored
		}
		return out, nil
	default:
		return v, nil
	}
}

func lookupKey(values map[string]interface{}, key string) interface{} {
	if values == nil {
		return nil
	}
	if value, ok := values[key]; ok {
		return value
	}
	for name, value := range values {
		if strings.EqualFold(name, key) {
			return value
		}
	}
	return nil
}

func isMap(value interface{}) bool {
	_, ok := value.(map[string]interface{})
	return ok
}

func maskSecrets(value interface{}, schema *configschema.Schema) interface{} {
	return MaskSecrets(value, schema)
}

func restoreSecrets(submitted, current interface{}, path []string) (interface{}, error) {
	return RestoreSecrets(submitted, current, path)
}

// secretStrings collects every secret value at a schema-marked secret path.
func secretStrings(value interface{}, schema *configschema.Schema, out map[string]struct{}) {
	switch v := value.(type) {
	case map[string]interface{}:
		for key, item := range v {
			child := schema.Child(key)
			if child != nil && child.Secret && !isMap(item) {
				collectStrings(item, out)
				continue
			}
			secretStrings(item, child, out)
		}
	case []interface{}:
		for _, item := range v {
			secretStrings(item, schema.Item(), out)
		}
	}
}

func collectStrings(value interface{}, out map[string]struct{}) {
	switch v := value.(type) {
	case string:
		if v != "" && v != SecretPlaceholder {
			out[v] = struct{}{}
		}
	case []interface{}:
		for _, item := range v {
			collectStrings(item, out)
		}
	case []string:
		for _, item := range v {
			collectStrings(item, out)
		}
	case map[string]interface{}:
		for _, item := range v {
			collectStrings(item, out)
		}
	}
}

// RedactSecretValues replaces known secret values from documents in text with SecretPlaceholder.
// Short values are left alone so ordinary words and numbers in diagnostics are not mangled.
func RedactSecretValues(text string, schema *configschema.Schema, documents ...map[string]interface{}) string {
	secrets := map[string]struct{}{}
	for _, document := range documents {
		secretStrings(document, schema, secrets)
	}
	candidates := make([]string, 0, len(secrets)*2)
	for secret := range secrets {
		if len(secret) < 4 {
			continue
		}
		candidates = append(candidates, secret)
		// Rendered TOML/YAML/JSON escapes backslashes and quotes.
		escaped := strings.ReplaceAll(secret, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		if escaped != secret {
			candidates = append(candidates, escaped)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if len(candidates[i]) != len(candidates[j]) {
			return len(candidates[i]) > len(candidates[j])
		}
		return candidates[i] < candidates[j]
	})
	for _, candidate := range candidates {
		text = strings.ReplaceAll(text, candidate, SecretPlaceholder)
	}
	return text
}

// sanitizeImport prepares an imported document for the editor. Secret values in the file are
// never returned to the browser: each becomes a placeholder when the current configuration has a
// value to keep, and is otherwise dropped and counted. A redacted value (SecretPlaceholder, as
// written by an export) keeps the current secret when one exists.
func sanitizeImport(value interface{}, schema *configschema.Schema, current interface{}) (interface{}, int) {
	switch v := value.(type) {
	case map[string]interface{}:
		currentMap, _ := current.(map[string]interface{})
		out := make(map[string]interface{}, len(v))
		ignored := 0
		for key, item := range v {
			child := schema.Child(key)
			existing := lookupKey(currentMap, key)
			if child != nil && child.Secret && !isMap(item) {
				if existing != nil {
					out[key] = SecretPlaceholder
				} else {
					ignored++
				}
				continue
			}
			sanitized, n := sanitizeImport(item, child, existing)
			out[key] = sanitized
			ignored += n
		}
		return out, ignored
	case []interface{}:
		currentList, _ := current.([]interface{})
		out := make([]interface{}, len(v))
		ignored := 0
		for i, item := range v {
			var existing interface{}
			if i < len(currentList) {
				existing = currentList[i]
			}
			sanitized, n := sanitizeImport(item, schema.Item(), existing)
			out[i] = sanitized
			ignored += n
		}
		return out, ignored
	default:
		return v, 0
	}
}
