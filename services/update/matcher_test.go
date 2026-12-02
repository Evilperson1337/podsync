package update

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

func TestNotTitleFilterIssue798(t *testing.T) {
	// https://github.com/mxpv/podsync/issues/798
	filters := &feed.Filters{
		NotTitle:    "(?i)^(holy mass|holy sacrifice|the holy)( |$)",
		MinDuration: 600,
	}

	// Titles starting with pattern should be excluded
	assert.False(t, matchFilters(&model.Episode{ID: "1", Title: "Holy Mass — Tuesday", Duration: 3600}, filters))
	assert.False(t, matchFilters(&model.Episode{ID: "2", Title: "The Holy Sacrifice of the Mass", Duration: 3600}, filters))
	assert.False(t, matchFilters(&model.Episode{ID: "3", Title: "The Holy Mass (Latin)", Duration: 3600}, filters))

	// Titles NOT starting with pattern should be included
	assert.True(t, matchFilters(&model.Episode{ID: "4", Title: "Homily: The Parable of the Good Samaritan", Duration: 1200}, filters))
	assert.True(t, matchFilters(&model.Episode{ID: "5", Title: "Sermon — Love Your Enemies", Duration: 1800}, filters))
	assert.True(t, matchFilters(&model.Episode{ID: "6", Title: "Reflection on Today's Gospel", Duration: 900}, filters))
}

// TestMatchFiltersWithDecisionBoundaries covers each filter dimension independently, including the
// exact boundary values (MaxDuration/MinDuration/MaxAge/MinAge are inclusive limits, not exclusive),
// and checks the returned decision metadata used for diagnostics, not just the pass/fail result.
func TestMatchFiltersWithDecisionBoundaries(t *testing.T) {
	base := func() *model.Episode {
		return &model.Episode{ID: "ep", Title: "Episode Title", Description: "Episode Description", Duration: 100, PubDate: time.Now()}
	}

	tests := []struct {
		name       string
		filters    *feed.Filters
		episode    *model.Episode
		wantMatch  bool
		wantReason string
	}{
		{"no filters", &feed.Filters{}, base(), true, ""},
		{"title include matches", &feed.Filters{Title: "Episode"}, base(), true, ""},
		{"title include does not match", &feed.Filters{Title: "Nope"}, base(), false, model.ReasonExcludedByPattern},
		{"title exclude matches", &feed.Filters{NotTitle: "Episode"}, base(), false, model.ReasonExcludedByPattern},
		{"description include matches", &feed.Filters{Description: "Description"}, base(), true, ""},
		{"description exclude matches", &feed.Filters{NotDescription: "Description"}, base(), false, model.ReasonExcludedByPattern},
		{"invalid regex does not exclude", &feed.Filters{Title: "("}, base(), true, ""},
		{"duration at max is not excluded", &feed.Filters{MaxDuration: 100}, base(), true, ""},
		{"duration above max is excluded", &feed.Filters{MaxDuration: 99}, base(), false, model.ReasonDurationAboveMaximum},
		{"duration at min is not excluded", &feed.Filters{MinDuration: 100}, base(), true, ""},
		{"duration below min is excluded", &feed.Filters{MinDuration: 101}, base(), false, model.ReasonDurationBelowMinimum},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decision := matchFiltersWithDecision(tt.episode, tt.filters)
			assert.Equal(t, tt.wantMatch, decision.Matched)
			if !tt.wantMatch {
				assert.Equal(t, tt.wantReason, decision.ReasonCode)
				assert.Equal(t, model.DecisionSourceConfiguration, decision.Source)
				assert.NotEmpty(t, decision.Reason)
			}
		})
	}
}

// TestMatchFiltersWithDecisionAge covers MaxAge/MinAge, which are computed from time.Now() rather
// than fixed field comparisons, using ages far enough from the boundary to be immune to test flakes
// from the sub-day rounding in matchFiltersWithDecision (dateDiff is truncated to whole days).
func TestMatchFiltersWithDecisionAge(t *testing.T) {
	old := &model.Episode{ID: "old", Title: "t", PubDate: time.Now().Add(-10 * 24 * time.Hour)}
	recent := &model.Episode{ID: "recent", Title: "t", PubDate: time.Now()}

	assert.False(t, matchFilters(old, &feed.Filters{MaxAge: 5}), "older than MaxAge should be excluded")
	assert.True(t, matchFilters(recent, &feed.Filters{MaxAge: 5}), "newer than MaxAge should be included")

	assert.False(t, matchFilters(recent, &feed.Filters{MinAge: 5}), "newer than MinAge should be excluded")
	assert.True(t, matchFilters(old, &feed.Filters{MinAge: 5}), "older than MinAge should be included")
}
