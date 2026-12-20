package model

import (
	"errors"
)

// Sentinel errors returned by storage and provider implementations. Callers compare against these
// with errors.Is rather than matching on message text.
var (
	// ErrAlreadyExists is returned when creating an object that already exists under the same key.
	ErrAlreadyExists = errors.New("object already exists")
	// ErrNotFound is returned when looking up a feed, episode, or record that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrQuotaExceeded is returned when a provider API call is rejected for exceeding its quota or
	// rate limit.
	ErrQuotaExceeded = errors.New("query limit is exceeded")
)
