package update

import (
	"context"
	"errors"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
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

// AUDIO-01: no submitted segments (the expected skip) and a SponsorBlock outage are recorded under
// different states in the episode's trim record. Neither fails the episode, so neither raises an
// update failure; only the outage is reported as a warning.
func TestSponsorBlockOutageAndExpectedSkipAreRecordedApart(t *testing.T) {
	config := &feed.Config{ID: "show", Custom: feed.Custom{SponsorBlock: feed.SponsorBlock{Enabled: true, Categories: []string{"sponsor"}}}}
	collect := func(m *Manager) (*model.TrimRecord, []matchedRule) {
		record := &model.TrimRecord{}
		matches, err := m.collectSponsorBlockMatches(context.Background(), config, &model.Episode{ID: "abc"}, record, log.NewEntry(log.New()))
		require.NoError(t, err, "SponsorBlock never fails the episode")
		return record, matches
	}

	skipped, matches := collect(newPlanManager(nil, nil))
	assert.Empty(t, matches)
	assert.Equal(t, []model.TrimSource{{Source: "sponsorblock", State: sponsorBlockOK, Selected: []string{"sponsor"}}}, skipped.Sources)

	outage, matches := collect(newPlanManager(nil, errors.New("503 from the API")))
	assert.Empty(t, matches)
	require.Len(t, outage.Sources, 1)
	assert.Equal(t, sponsorBlockUnavailable, outage.Sources[0].State)
	assert.Contains(t, outage.Sources[0].Message, "503 from the API")

	for _, line := range TrimReport("abc.mp3", "abc", skipped) {
		assert.NotEqual(t, ReportWarn, line.Tone, "no submitted segments is not a warning: %s", line.Text)
	}
	warned := false
	for _, line := range TrimReport("abc.mp3", "abc", outage) {
		warned = warned || line.Tone == ReportWarn
	}
	assert.True(t, warned, "the outage is reported")
}
