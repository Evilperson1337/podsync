package overlay

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// fakeProvider is a Provider that records whether (and in what order, via calls) it ran and
// optionally fails, for testing Manager in isolation from any real provider implementation.
type fakeProvider struct {
	name   string
	err    error
	called bool
	calls  *[]string
}

func (p *fakeProvider) Name() string { return p.name }

func (p *fakeProvider) Apply(_ context.Context, _ *feed.Config, _ *model.Feed) error {
	p.called = true
	if p.calls != nil {
		*p.calls = append(*p.calls, p.name)
	}
	return p.err
}

func TestManagerApplyNilManagerIsNoOp(t *testing.T) {
	var m *Manager
	err := m.Apply(context.Background(), &feed.Config{}, &model.Feed{})
	assert.NoError(t, err)
}

func TestManagerApplyRunsProvidersInOrder(t *testing.T) {
	var calls []string
	first := &fakeProvider{name: "first", calls: &calls}
	second := &fakeProvider{name: "second", calls: &calls}
	m := NewManager(first, second)

	require.NoError(t, m.Apply(context.Background(), &feed.Config{}, &model.Feed{}))
	assert.Equal(t, []string{"first", "second"}, calls)
}

// TestManagerApplyContinuesAfterProviderError confirms a failing provider does not stop later
// providers from running and does not make Apply itself return an error: overlays are best-effort
// and must never fail the feed build they enrich.
func TestManagerApplyContinuesAfterProviderError(t *testing.T) {
	failing := &fakeProvider{name: "failing", err: errors.New("boom")}
	after := &fakeProvider{name: "after"}
	m := NewManager(failing, after)

	err := m.Apply(context.Background(), &feed.Config{}, &model.Feed{})
	assert.NoError(t, err, "a provider error must not propagate out of Apply")
	assert.True(t, failing.called)
	assert.True(t, after.called, "a later provider must still run after an earlier one fails")
}

func TestManagerApplySkipsNilProvider(t *testing.T) {
	after := &fakeProvider{name: "after"}
	m := NewManager(nil, after)

	require.NoError(t, m.Apply(context.Background(), &feed.Config{}, &model.Feed{}))
	assert.True(t, after.called)
}

func TestNewDefaultManagerUsesRSSProvider(t *testing.T) {
	m := NewDefaultManager(nil)
	require.Len(t, m.providers, 1)
	assert.Equal(t, "rss", m.providers[0].Name())
}
