package main

import (
	"os"
	"sort"
	"strings"

	"github.com/mxpv/podsync/pkg/model"
	"github.com/pkg/errors"
)

const (
	envRefPrefix  = "env:"
	fileRefPrefix = "file:"
)

// resolveTokenReferences replaces each "env:NAME" and "file:PATH" token entry with the secret it
// names. Values are split on whitespace, so a reference can hold several keys for rotation, as the
// environment variables do. Entries without a prefix are literal keys. The providers that hold
// literal keys are returned so the caller can warn about them.
//
// Errors name the provider and the variable or file, never the value.
func resolveTokenReferences(tokens map[model.Provider]StringSlice) ([]model.Provider, error) {
	providers := make([]model.Provider, 0, len(tokens))
	for provider := range tokens {
		providers = append(providers, provider)
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i] < providers[j] })

	var literal []model.Provider
	for _, provider := range providers {
		var (
			resolved   = make(StringSlice, 0, len(tokens[provider]))
			hasLiteral bool
		)
		for _, entry := range tokens[provider] {
			switch {
			case strings.HasPrefix(entry, envRefPrefix):
				name := strings.TrimPrefix(entry, envRefPrefix)
				value, ok := os.LookupEnv(name)
				keys := strings.Fields(value)
				if !ok || len(keys) == 0 {
					return nil, errors.Errorf("tokens.%s refers to environment variable %s, which is not set", provider, name)
				}
				resolved = append(resolved, keys...)
			case strings.HasPrefix(entry, fileRefPrefix):
				path := strings.TrimPrefix(entry, fileRefPrefix)
				data, err := os.ReadFile(path)
				if err != nil {
					return nil, errors.Wrapf(err, "tokens.%s refers to file %s", provider, path)
				}
				keys := strings.Fields(string(data))
				if len(keys) == 0 {
					return nil, errors.Errorf("tokens.%s refers to file %s, which holds no keys", provider, path)
				}
				resolved = append(resolved, keys...)
			default:
				hasLiteral = true
				resolved = append(resolved, entry)
			}
		}
		tokens[provider] = resolved
		if hasLiteral {
			literal = append(literal, provider)
		}
	}
	return literal, nil
}
