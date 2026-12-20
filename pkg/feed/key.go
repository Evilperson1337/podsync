package feed

import (
	"sync"

	"github.com/pkg/errors"
)

// KeyProvider supplies a provider API key on demand. It exists so a feed builder can be handed one
// key up front while the actual key used may rotate between calls (see RotatedKeyProvider), without
// the builder needing to know which strategy is in effect.
type KeyProvider interface {
	Get() string
}

// StaticKeyProvider always returns the same key. Unlike FixedKeyProvider it may hold an empty key;
// it backs providers (e.g. Rumble) that don't require an API key at all.
type StaticKeyProvider struct {
	key string
}

// NewStaticKeyProvider creates a StaticKeyProvider for key, which may be empty.
func NewStaticKeyProvider(key string) KeyProvider {
	return StaticKeyProvider{key: key}
}

func (p StaticKeyProvider) Get() string {
	return p.key
}

// NewKeyProvider builds the appropriate KeyProvider for a configured list of API keys: an error for
// an empty list, a FixedKeyProvider for a single key, or a RotatedKeyProvider that cycles through
// all of them for two or more. Configuring multiple keys lets a feed spread its request volume
// across several API quotas.
func NewKeyProvider(keys []string) (KeyProvider, error) {
	switch len(keys) {
	case 0:
		return nil, errors.New("no keys")
	case 1:
		return NewFixedKey(keys[0])
	default:
		return NewRotatedKeys(keys)
	}
}

// FixedKeyProvider always returns the same, non-empty key.
type FixedKeyProvider struct {
	key string
}

// NewFixedKey creates a FixedKeyProvider for key, rejecting an empty key.
func NewFixedKey(key string) (KeyProvider, error) {
	if key == "" {
		return nil, errors.New("key can't be empty")
	}

	return &FixedKeyProvider{key: key}, nil
}

func (p FixedKeyProvider) Get() string {
	return p.key
}

// RotatedKeyProvider cycles through a fixed list of keys in round-robin order, one per Get call, to
// spread request volume (and rate-limit exposure) across multiple API keys/tokens.
type RotatedKeyProvider struct {
	keys  []string
	lock  sync.Mutex
	index int
}

// NewRotatedKeys creates a RotatedKeyProvider over keys, requiring at least two: a single key should
// use NewFixedKey instead, which needs no locking.
func NewRotatedKeys(keys []string) (KeyProvider, error) {
	if len(keys) < 2 {
		return nil, errors.Errorf("at least 2 keys required (got %d)", len(keys))
	}

	return &RotatedKeyProvider{keys: keys, index: 0}, nil
}

// Get returns the next key in rotation. It is safe for concurrent use.
func (p *RotatedKeyProvider) Get() string {
	p.lock.Lock()
	defer p.lock.Unlock()

	current := p.index % len(p.keys)
	p.index++

	return p.keys[current]
}
