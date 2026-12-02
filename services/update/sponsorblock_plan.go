package update

import (
	"context"
	"fmt"
	"math"

	"github.com/mxpv/podsync/internal/sponsorblock"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

// SponsorBlock states reported by planSponsorBlock.
const (
	sponsorBlockDisabled    = "disabled"
	sponsorBlockOK          = "ok"
	sponsorBlockNoVideoID   = "no_video_id"
	sponsorBlockUnavailable = "unavailable"
)

// plannedSegment is a SponsorBlock segment with the decision made about it.
type plannedSegment struct {
	Segment sponsorblock.Segment
	Removed bool
	Reason  string
}

// sponsorBlockPlan is what SponsorBlock reports for an episode and which of it settings remove.
type sponsorBlockPlan struct {
	State    string
	Message  string
	Segments []plannedSegment
}

// Tolerance for the video length a submission was made against: the larger of 10 seconds and 5%.
func durationMismatch(reported, actual float64) bool {
	if reported <= 0 || actual <= 0 {
		return false
	}
	return math.Abs(reported-actual) > math.Max(10, actual*0.05)
}

// planSponsorBlock looks up an episode's SponsorBlock segments and decides which to remove: the
// category must be selected, the submission must meet the feed's minimum votes (unless a moderator
// locked it), and it must have been made against a video of about the same length. Downloads and
// the admin preview share it so they always agree. originalSeconds is the length of the original
// recording, or 0 when unknown.
func (u *Manager) planSponsorBlock(ctx context.Context, config feed.SponsorBlock, episode *model.Episode, originalSeconds float64) sponsorBlockPlan {
	if !config.Enabled {
		return sponsorBlockPlan{State: sponsorBlockDisabled, Message: "SponsorBlock is off for this feed, so nothing is looked up or removed."}
	}
	videoID := sponsorBlockVideoID(episode)
	if videoID == "" {
		return sponsorBlockPlan{State: sponsorBlockNoVideoID, Message: "This episode has no video ID to look up."}
	}
	segments, err := u.sponsorBlockSegments(ctx, videoID)
	if err != nil {
		return sponsorBlockPlan{State: sponsorBlockUnavailable, Message: "SponsorBlock could not be reached: " + err.Error()}
	}
	plan := sponsorBlockPlan{State: sponsorBlockOK}
	if len(segments) == 0 {
		plan.Message = "SponsorBlock has no submitted segments for this video."
	}
	selected := map[string]bool{}
	for _, category := range config.Categories {
		selected[category] = true
	}
	for _, segment := range segments {
		decision := plannedSegment{Segment: segment}
		switch {
		case !selected[segment.Category]:
			decision.Reason = fmt.Sprintf("Category %q is not selected for removal in this feed's SponsorBlock settings.", segment.Category)
		case config.MinVotes > 0 && segment.Votes < config.MinVotes && !segment.Locked:
			decision.Reason = fmt.Sprintf("Only %d vote(s), below this feed's minimum of %d, and not locked by a moderator.", segment.Votes, config.MinVotes)
		case durationMismatch(segment.VideoDuration, originalSeconds):
			decision.Reason = fmt.Sprintf("Submitted for a %.0fs video but this episode is %.0fs, so its times may be wrong.", segment.VideoDuration, originalSeconds)
		default:
			decision.Removed = true
			decision.Reason = fmt.Sprintf("Category %q is selected for removal.", segment.Category)
		}
		plan.Segments = append(plan.Segments, decision)
	}
	return plan
}

// originalSeconds returns the original recording's length when it is known: from the processing
// record if there is one, otherwise the episode's own duration when it has never been trimmed.
func originalSeconds(episode *model.Episode) float64 {
	if episode == nil {
		return 0
	}
	if episode.Trim != nil && episode.Trim.OriginalSeconds > 0 {
		return episode.Trim.OriginalSeconds
	}
	if episode.Trim == nil {
		return float64(episode.Duration)
	}
	return 0
}
