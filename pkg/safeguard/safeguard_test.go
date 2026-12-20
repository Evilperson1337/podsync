package safeguard

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type plan struct {
	Feed  string
	Files []string
}

func TestTypedSealNeedsTheTokenAndTheExactText(t *testing.T) {
	seal, err := Typed(plan{Feed: "news", Files: []string{"news/a.mp3"}}, "news")
	require.NoError(t, err)
	require.Len(t, seal.Token, 64)

	assert.ErrorIs(t, seal.Check(Request{Confirm: "news"}), ErrNoPlan)
	assert.ErrorIs(t, seal.Check(Request{Token: seal.Token}), ErrNotTyped)
	for _, typed := range []string{"News", "news ", " news", "new", "news2"} {
		assert.ErrorIs(t, seal.Check(Request{Token: seal.Token, Confirm: typed}), ErrNotTyped, typed)
	}
	assert.ErrorIs(t, seal.Check(Request{Token: seal.Token, Confirmed: true}), ErrNotTyped, "a confirm flag is not a typed confirmation")
	assert.NoError(t, seal.Check(Request{Token: seal.Token, Confirm: "news"}))
}

func TestAChangedPlanMakesTheTokenStale(t *testing.T) {
	before, err := Typed(plan{Feed: "news", Files: []string{"news/a.mp3"}}, "news")
	require.NoError(t, err)
	after, err := Typed(plan{Feed: "news", Files: []string{"news/a.mp3", "news/b.mp3"}}, "news")
	require.NoError(t, err)
	assert.NotEqual(t, before.Token, after.Token)
	assert.ErrorIs(t, after.Check(Request{Token: before.Token, Confirm: "news"}), ErrStale)

	same, err := Typed(plan{Feed: "news", Files: []string{"news/a.mp3"}}, "news")
	require.NoError(t, err)
	assert.Equal(t, before.Token, same.Token, "the same plan seals to the same token")
}

func TestPlainSealNeedsTheConfirmFlag(t *testing.T) {
	seal, err := Plain(plan{Feed: "news"})
	require.NoError(t, err)
	assert.Empty(t, seal.Confirm)
	assert.ErrorIs(t, seal.Check(Request{Confirmed: true}), ErrNoPlan)
	assert.ErrorIs(t, seal.Check(Request{Token: seal.Token}), ErrNotConfirmed)
	assert.ErrorIs(t, seal.Check(Request{Token: strings.Repeat("0", 64), Confirmed: true}), ErrStale)
	assert.NoError(t, seal.Check(Request{Token: seal.Token, Confirmed: true}))
}
