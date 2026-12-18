package feed

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewFixedKey(t *testing.T) {
	key, err := NewFixedKey("123")
	assert.NoError(t, err)

	assert.EqualValues(t, "123", key.Get())
	assert.EqualValues(t, "123", key.Get())
}

func TestNewFixedKeyRejectsEmpty(t *testing.T) {
	_, err := NewFixedKey("")
	assert.Error(t, err)
}

func TestNewRotatedKeys(t *testing.T) {
	key, err := NewRotatedKeys([]string{"123", "456"})
	assert.NoError(t, err)

	assert.EqualValues(t, "123", key.Get())
	assert.EqualValues(t, "456", key.Get())

	assert.EqualValues(t, "123", key.Get())
	assert.EqualValues(t, "456", key.Get())
}

func TestNewRotatedKeysRequiresAtLeastTwo(t *testing.T) {
	_, err := NewRotatedKeys(nil)
	assert.Error(t, err)

	_, err = NewRotatedKeys([]string{"only-one"})
	assert.Error(t, err)
}

// TestRotatedKeyProviderGetConcurrent exercises the concurrency guarantee documented on
// RotatedKeyProvider.Get: every call must return one of the configured keys, and none may be
// skipped or duplicated beyond what round-robin rotation implies, even under concurrent access.
// Run with -race to catch data races on the shared index.
func TestRotatedKeyProviderGetConcurrent(t *testing.T) {
	keys := []string{"a", "b", "c", "d"}
	provider, err := NewRotatedKeys(keys)
	require.NoError(t, err)

	const callsPerGoroutine = 100
	const goroutines = 8
	counts := make(map[string]int)
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < callsPerGoroutine; j++ {
				key := provider.Get()
				mu.Lock()
				counts[key]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	total := 0
	for _, key := range keys {
		total += counts[key]
	}
	assert.Equal(t, goroutines*callsPerGoroutine, total, "every Get call must return one of the configured keys")
	// Round-robin over a fixed key set and a total call count that is a multiple of len(keys)
	// guarantees each key is returned exactly the same number of times.
	for _, key := range keys {
		assert.Equal(t, goroutines*callsPerGoroutine/len(keys), counts[key], "key %q", key)
	}
}

func TestNewKeyProvider(t *testing.T) {
	_, err := NewKeyProvider(nil)
	assert.Error(t, err, "no keys configured")

	single, err := NewKeyProvider([]string{"solo"})
	require.NoError(t, err)
	assert.IsType(t, &FixedKeyProvider{}, single)
	assert.Equal(t, "solo", single.Get())

	rotated, err := NewKeyProvider([]string{"a", "b"})
	require.NoError(t, err)
	assert.IsType(t, &RotatedKeyProvider{}, rotated)
}

func TestNewStaticKeyProvider(t *testing.T) {
	assert.Equal(t, "", NewStaticKeyProvider("").Get())
	assert.Equal(t, "value", NewStaticKeyProvider("value").Get())
}
