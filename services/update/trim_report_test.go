package update

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
)

func texts(lines []ReportLine) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = line.Text
	}
	return out
}

func TestTrimReportSponsorBlock(t *testing.T) {
	record := &model.TrimRecord{
		OriginalSeconds: 212, FinalSeconds: 200, Applied: true,
		Sources: []model.TrimSource{{Source: "sponsorblock", State: "ok", Found: 3, Selected: []string{"intro", "outro", "sponsor"}}},
		Segments: []model.TrimSegment{
			{Source: "sponsorblock", Category: "intro", Start: 0, End: 5, Removed: true},
			{Source: "sponsorblock", Category: "sponsor", Start: 60, End: 70, Removed: false, Reason: "Only 1 vote(s), below this feed's minimum of 3."},
			{Source: "sponsorblock", Category: "selfpromo", Start: 100, End: 110},
		},
	}
	lines := TrimReport("dQw4w9WgXcQ.mp3", "dQw4w9WgXcQ", record)
	assert.Equal(t, []string{
		"Looked up SponsorBlock for 'dQw4w9WgXcQ.mp3' (video ID dQw4w9WgXcQ)",
		"intro found at 0:00–0:05, trimming",
		"outro not found",
		"sponsor found at 1:00–1:10 but kept: Only 1 vote(s), below this feed's minimum of 3.",
		"selfpromo found at 1:40–1:50, not selected for removal, kept",
		"Cut 0:12 from 'dQw4w9WgXcQ.mp3' (3:32 → 3:20)",
	}, texts(lines))
	assert.Equal(t, ReportOK, lines[1].Tone)
	assert.Equal(t, ReportInfo, lines[2].Tone)
	assert.Equal(t, ReportWarn, lines[3].Tone)
	assert.Equal(t, ReportOK, lines[len(lines)-1].Tone)
}

func TestTrimReportSignatureSilenceAndProblems(t *testing.T) {
	confidence := 0.93
	record := &model.TrimRecord{
		OriginalSeconds: 100, FinalSeconds: 100,
		Sources: []model.TrimSource{
			{Source: "signature", State: "ok", Message: "intro.wav", Found: 1},
			{Source: "signature", State: "ok", Message: "outro.wav", Found: 0},
			{Source: "signature", State: "error", Message: "gone.wav: the signature file is missing"},
			{Source: "sponsorblock", State: "unavailable", Message: "SponsorBlock could not be reached: timeout"},
			{Source: "silence", State: "ok", Found: 2},
		},
		Segments: []model.TrimSegment{
			{Source: "signature", Category: "intro.wav", Start: 0, End: 8, Confidence: &confidence, Removed: false, Reason: "Not removed: the trim plan was skipped."},
			{Source: "silence", Category: "silence", Start: 20, End: 30, Removed: true},
			{Source: "silence", Category: "silence", Start: 50, End: 51},
		},
	}
	lines := TrimReport("ep.mp3", "ep", record)
	got := texts(lines)
	require.Len(t, got, 6)
	assert.Equal(t, "Signature 'intro.wav' found at 0:00–0:08 (confidence 93%), kept. Not removed: the trim plan was skipped.", got[0])
	assert.Equal(t, "Signature 'outro.wav' not found in 'ep.mp3'", got[1])
	assert.Equal(t, "Signature rule skipped: gone.wav: the signature file is missing", got[2])
	assert.Equal(t, "SponsorBlock was not used for 'ep.mp3': SponsorBlock could not be reached: timeout", got[3])
	assert.Equal(t, "Found 2 silences in 'ep.mp3', shortened 1 (0:20–0:30, 0:50–0:51)", got[4])
	assert.Equal(t, "Nothing was cut from 'ep.mp3': the trim was skipped", got[5])
	assert.Equal(t, ReportWarn, lines[5].Tone)
}

func TestTrimReportWhenNothingFound(t *testing.T) {
	assert.Nil(t, TrimReport("x.mp3", "x", nil))
	record := &model.TrimRecord{OriginalSeconds: 60, FinalSeconds: 60, Sources: []model.TrimSource{{Source: "sponsorblock", State: "ok"}}}
	assert.Equal(t, []string{
		"Looked up SponsorBlock for 'x.mp3' (video ID x)",
		"SponsorBlock has no segments for this video",
		"Nothing to cut in 'x.mp3'",
	}, texts(TrimReport("x.mp3", "x", record)))
}
