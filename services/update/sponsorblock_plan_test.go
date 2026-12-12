package update

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/internal/sponsorblock"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

func newPlanManager(segments []sponsorblock.Segment, err error) *Manager {
	m := &Manager{}
	m.skipCache.fetch = func(context.Context, string) ([]sponsorblock.Segment, error) { return segments, err }
	return m
}

func seg(category string, start, end int, votes int, locked bool, videoDuration float64) sponsorblock.Segment {
	return sponsorblock.Segment{Category: category, Start: time.Duration(start) * time.Second, End: time.Duration(end) * time.Second, Votes: votes, Locked: locked, VideoDuration: videoDuration}
}

func TestPlanSponsorBlockDecisions(t *testing.T) {
	m := newPlanManager([]sponsorblock.Segment{
		seg("sponsor", 10, 20, 5, false, 600),   // removed
		seg("intro", 0, 5, 5, false, 600),       // category not selected
		seg("selfpromo", 30, 40, 1, false, 600), // too few votes
		seg("selfpromo", 50, 60, 1, true, 600),  // locked beats the vote threshold
		seg("sponsor", 70, 80, 9, false, 1200),  // submitted for a different cut
	}, nil)
	config := feed.SponsorBlock{Enabled: true, Categories: []string{"sponsor", "selfpromo"}, MinVotes: 3}
	plan := m.planSponsorBlock(context.Background(), config, &model.Episode{ID: "abc"}, 600)

	require.Equal(t, sponsorBlockOK, plan.State)
	require.Len(t, plan.Segments, 5)
	removed := make([]bool, 0, len(plan.Segments))
	for _, p := range plan.Segments {
		removed = append(removed, p.Removed)
	}
	assert.Equal(t, []bool{true, false, false, true, false}, removed)
	assert.Contains(t, plan.Segments[1].Reason, "not selected")
	assert.Contains(t, plan.Segments[2].Reason, "minimum of 3")
	assert.Contains(t, plan.Segments[4].Reason, "times may be wrong")
}

func TestPlanSponsorBlockStates(t *testing.T) {
	config := feed.SponsorBlock{Enabled: true, Categories: []string{"sponsor"}}
	plan := newPlanManager(nil, errors.New("boom")).planSponsorBlock(context.Background(), config, &model.Episode{ID: "abc"}, 0)
	assert.Equal(t, sponsorBlockUnavailable, plan.State)
	assert.Contains(t, plan.Message, "boom")

	plan = newPlanManager(nil, nil).planSponsorBlock(context.Background(), feed.SponsorBlock{}, &model.Episode{ID: "abc"}, 0)
	assert.Equal(t, sponsorBlockDisabled, plan.State)

	plan = newPlanManager(nil, nil).planSponsorBlock(context.Background(), config, &model.Episode{}, 0)
	assert.Equal(t, sponsorBlockNoVideoID, plan.State)

	plan = newPlanManager(nil, nil).planSponsorBlock(context.Background(), config, &model.Episode{ID: "abc"}, 0)
	assert.Equal(t, sponsorBlockOK, plan.State)
	assert.Contains(t, plan.Message, "no submitted segments")
}

func TestOriginalSeconds(t *testing.T) {
	assert.Equal(t, 90.0, originalSeconds(&model.Episode{Duration: 90}), "never trimmed: the duration is the original")
	assert.Equal(t, 100.0, originalSeconds(&model.Episode{Duration: 90, Trim: &model.TrimRecord{OriginalSeconds: 100}}))
	assert.Zero(t, originalSeconds(&model.Episode{Duration: 90, Trim: &model.TrimRecord{}}), "trimmed with no recorded original: unknown")
	assert.Zero(t, originalSeconds(nil))
}
