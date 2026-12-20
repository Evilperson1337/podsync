package audiosig

import (
	"math/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func randomEnvelope(rng *rand.Rand, frames int) []float64 {
	env := make([]float64, frames)
	for i := range env {
		env[i] = rng.NormFloat64()
	}
	return env
}

// withJingle returns a random envelope of frames length with jingle written at frame at.
func withJingle(rng *rand.Rand, frames int, jingle []float64, at int) []float64 {
	env := randomEnvelope(rng, frames)
	copy(env[at:], jingle)
	return env
}

func TestFindRepeatsLocatesSharedJingle(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	jingle := randomEnvelope(rng, 250) // 10s at 25 fps
	envelopes := [][]float64{
		withJingle(rng, 2500, jingle, 100), // 4.0s
		withJingle(rng, 2500, jingle, 25),  // 1.0s
		withJingle(rng, 2500, jingle, 400), // 16.0s
		randomEnvelope(rng, 2500),          // an episode without the jingle
	}

	repeat, ok := FindRepeats(envelopes, RepeatOptions{})
	require.True(t, ok)
	assert.Equal(t, 2, repeat.Support(), "found in the other two episodes that contain it")
	assert.InDelta(t, 10, (repeat.End - repeat.Start).Seconds(), 0.7, "the ends are refined to where the audio really agrees")
	assert.Greater(t, repeat.Score, 0.9)

	// Positions are consistent with where the jingle was placed.
	starts := map[int]float64{0: 4, 1: 1, 2: 16}
	reference := starts[repeat.Reference]
	for _, match := range repeat.Matches {
		want := starts[match.Input] + (repeat.Start.Seconds() - reference)
		assert.InDelta(t, want, match.Start.Seconds(), 0.3, "input %d", match.Input)
		assert.NotEqual(t, 3, match.Input, "the episode without the jingle must not match")
	}
}

func TestFindRepeatsRejectsUnrelatedAudio(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	envelopes := [][]float64{randomEnvelope(rng, 2500), randomEnvelope(rng, 2500), randomEnvelope(rng, 2500)}
	_, ok := FindRepeats(envelopes, RepeatOptions{})
	assert.False(t, ok)
}

func TestFindRepeatsNeedsEnoughSupportAndLength(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	jingle := randomEnvelope(rng, 250)
	two := [][]float64{withJingle(rng, 1500, jingle, 50), withJingle(rng, 1500, jingle, 75)}
	_, ok := FindRepeats(two, RepeatOptions{MinSupport: 2})
	assert.False(t, ok, "with two inputs a repeat has support 1, below the minimum")
	_, ok = FindRepeats(two, RepeatOptions{MinSupport: 1})
	assert.True(t, ok)

	short := randomEnvelope(rng, 40)
	_, ok = FindRepeats([][]float64{short, short, short}, RepeatOptions{})
	assert.False(t, ok, "inputs shorter than a piece cannot match")

	long := randomEnvelope(rng, 500) // 20s
	capped, ok := FindRepeats([][]float64{withJingle(rng, 2000, long, 0), withJingle(rng, 2000, long, 50)}, RepeatOptions{MinSupport: 1, MaxLength: 8 * time.Second})
	require.True(t, ok)
	assert.LessOrEqual(t, (capped.End - capped.Start).Seconds(), 8.01)
}
