package update

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/internal/sponsorblock"
	"github.com/mxpv/podsync/pkg/audiosig"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/model"
)

// Skip actions reported for a segment.
const (
	SkipActionRemove = "remove"
	SkipActionKeep   = "keep"
)

const (
	skipSourceSponsorBlock = "sponsorblock"
	skipSourceSignature    = "signature"
	skipSourceSilence      = "silence"

	// sponsorBlockCacheTTL bounds how long looked-up SponsorBlock segments are reused, so browsing
	// an episode page does not query the public API on every refresh.
	sponsorBlockCacheTTL = 10 * time.Minute
	waveformWindow       = 500 * time.Millisecond
	waveformSampleRate   = 800
	waveformMaxPoints    = 1200
	waveformCacheSize    = 16
)

// SkipSegment is one range of an episode that a skip source reports, in seconds on the original
// recording's timeline.
type SkipSegment struct {
	Source     string   `json:"source"`
	Category   string   `json:"category"`
	Start      float64  `json:"start"`
	End        float64  `json:"end"`
	Confidence *float64 `json:"confidence,omitempty"`
	// Action is "remove" when the feed's settings would cut the segment and "keep" when it is only reported.
	Action string `json:"action"`
	// Reason explains the action, to help troubleshoot why a segment is or is not removed.
	Reason string `json:"reason"`
}

// SkipSourceStatus describes the SponsorBlock source for a feed.
type SkipSourceStatus struct {
	Enabled    bool     `json:"enabled"`
	Categories []string `json:"categories"`
	MinVotes   int      `json:"min_votes"`
	// State is one of disabled, ok, no_video_id, unavailable.
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

// SkipSilenceStatus describes the silence-shortening setting for a feed.
type SkipSilenceStatus struct {
	Enabled     bool    `json:"enabled"`
	MinSeconds  float64 `json:"min_seconds"`
	ThresholdDB float64 `json:"threshold_db"`
	KeepSeconds float64 `json:"keep_seconds"`
}

// SkipRuleStatus is one configured signature rule and whether it has been checked on this episode.
type SkipRuleStatus struct {
	Rule      SignatureRule `json:"rule"`
	Checked   bool          `json:"checked"`
	CheckedAt *time.Time    `json:"checked_at,omitempty"`
	Matches   int           `json:"matches"`
	Error     string        `json:"error,omitempty"`
}

// SkipPreview is what the feed's skip sources report for one episode and what they would remove.
type SkipPreview struct {
	FeedID  string    `json:"feed_id"`
	ID      string    `json:"episode_id"`
	Title   string    `json:"title"`
	PubDate time.Time `json:"pub_date"`
	Size    int64     `json:"size"`
	// Duration is the original recording's length in seconds.
	Duration       float64 `json:"duration"`
	MediaAvailable bool    `json:"media_available"`
	// Recorded is what happened when the episode's media was last processed, when that was recorded.
	Recorded      *RecordedTrim     `json:"recorded,omitempty"`
	SponsorBlock  SkipSourceStatus  `json:"sponsorblock"`
	Silence       SkipSilenceStatus `json:"silence"`
	Rules         []SkipRuleStatus  `json:"rules"`
	Segments      []SkipSegment     `json:"segments"`
	RemoveSeconds float64           `json:"remove_seconds"`
	FinalSeconds  float64           `json:"final_seconds"`
	Notes         []string          `json:"notes"`
}

// RecordedTrim summarizes the trim recorded on an episode when its media was last processed.
type RecordedTrim struct {
	At              time.Time          `json:"at"`
	Applied         bool               `json:"applied"`
	OriginalSeconds float64            `json:"original_seconds"`
	FinalSeconds    float64            `json:"final_seconds"`
	Sources         []model.TrimSource `json:"sources"`
}

type sponsorBlockCacheEntry struct {
	at       time.Time
	segments []sponsorblock.Segment
}

type waveformCacheEntry struct {
	key      string
	duration float64
	peaks    []float64
}

// skipPreviewCache holds recent SponsorBlock lookups and waveforms.
type skipPreviewCache struct {
	mu sync.Mutex
	// fetch replaces the SponsorBlock lookup in tests.
	fetch     func(ctx context.Context, videoID string) ([]sponsorblock.Segment, error)
	sponsor   map[string]sponsorBlockCacheEntry
	waveforms []waveformCacheEntry
}

// SkipPreview reports the skip segments known for an episode: SponsorBlock segments for its video
// and signature matches from recent signature checks. Segments from settings that would remove them
// are marked "remove", and the total removed is computed with the same trim plan downloads use.
func (u *Manager) SkipPreview(ctx context.Context, feedID, episodeID string) (SkipPreview, error) {
	feedConfig, ok := u.currentFeeds()[feedID]
	if !ok {
		return SkipPreview{}, errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	episode, err := u.db.GetEpisode(ctx, feedID, episodeID)
	if err != nil {
		return SkipPreview{}, errors.Wrapf(err, "episode %q", episodeID)
	}
	preview := SkipPreview{
		FeedID: feedID, ID: episode.ID, Title: episode.Title, PubDate: episode.PubDate, Size: episode.Size,
		Duration: float64(episode.Duration), Rules: []SkipRuleStatus{}, Segments: []SkipSegment{}, Notes: []string{},
	}
	_, preview.MediaAvailable = u.episodeMediaPath(feedConfig, episode)
	record := episode.Trim
	if record != nil {
		preview.Recorded = &RecordedTrim{At: record.At, Applied: record.Applied, OriginalSeconds: record.OriginalSeconds, FinalSeconds: record.FinalSeconds, Sources: append([]model.TrimSource{}, record.Sources...)}
		// The stored duration is that of the trimmed media; the timeline is the original recording's.
		if record.OriginalSeconds > 0 {
			preview.Duration = record.OriginalSeconds
		}
	}
	logger := log.WithFields(log.Fields{"feed_id": feedID, "episode_id": episodeID})

	var matched []matchedRule

	// SponsorBlock.
	config := feedConfig.Custom.SponsorBlockConfig()
	plan := u.planSponsorBlock(ctx, config, episode, originalSeconds(episode))
	preview.SponsorBlock = SkipSourceStatus{Enabled: config.Enabled, Categories: append([]string{}, config.Categories...), MinVotes: config.MinVotes, State: plan.State, Message: plan.Message}
	var removals []timeRange
	for _, planned := range plan.Segments {
		action := SkipActionKeep
		if planned.Removed {
			action = SkipActionRemove
			removals = append(removals, timeRange{start: planned.Segment.Start, end: planned.Segment.End})
		}
		preview.Segments = append(preview.Segments, SkipSegment{
			Source: skipSourceSponsorBlock, Category: planned.Segment.Category,
			Start: planned.Segment.Start.Seconds(), End: planned.Segment.End.Seconds(), Action: action, Reason: planned.Reason,
		})
	}
	for _, remove := range mergeRanges(removals) {
		matched = append(matched, matchedRule{
			rule:   SignatureRule{Action: "remove_segment"},
			result: audiosig.Result{SignatureStart: remove.start, SignatureEnd: remove.end},
		})
	}

	// When SponsorBlock cannot be consulted now, fall back to what was recorded at processing time.
	if record != nil && preview.SponsorBlock.State != "ok" {
		shown := false
		for _, recorded := range record.Segments {
			if recorded.Source != skipSourceSponsorBlock {
				continue
			}
			shown = true
			action := SkipActionKeep
			if recorded.Removed {
				action = SkipActionRemove
			}
			preview.Segments = append(preview.Segments, SkipSegment{
				Source: skipSourceSponsorBlock, Category: recorded.Category, Start: recorded.Start, End: recorded.End,
				Action: action, Reason: "Recorded when the episode was processed. " + recorded.Reason,
			})
		}
		if shown {
			preview.SponsorBlock.Message = strings.TrimSpace(preview.SponsorBlock.Message + " Showing the segments recorded when the episode was processed.")
		}
	}

	// Silence is detected while processing, not on demand, so only the recorded result is shown.
	minSilence, thresholdDB, keepSilence := feedConfig.Silence.Resolved()
	preview.Silence = SkipSilenceStatus{Enabled: feedConfig.Silence.Enabled, MinSeconds: minSilence.Seconds(), ThresholdDB: thresholdDB, KeepSeconds: keepSilence.Seconds()}
	if record != nil {
		for _, recorded := range record.Segments {
			if recorded.Source != skipSourceSilence {
				continue
			}
			segment := SkipSegment{Source: skipSourceSilence, Category: "silence", Start: recorded.Start, End: recorded.End, Action: SkipActionKeep,
				Reason: "Recorded when the episode was processed. " + recorded.Reason}
			if preview.Silence.Enabled {
				cuts := silenceCuts([]audiosig.SilentRange{{Start: secondsToDuration(recorded.Start), End: secondsToDuration(recorded.End)}}, keepSilence)
				if len(cuts) > 0 && recorded.Removed {
					segment.Action = SkipActionRemove
					matched = append(matched, matchedRule{rule: SignatureRule{Action: "remove_segment"}, result: audiosig.Result{SignatureStart: cuts[0].start, SignatureEnd: cuts[0].end}})
				}
			} else if recorded.Removed {
				segment.Action = SkipActionRemove
			}
			preview.Segments = append(preview.Segments, segment)
		}
	}

	// Signature rules and recent checks.
	rules, _, _, rulesErr := LoadFeedSignatureRules(u.sigDir, feedConfig)
	if rulesErr != nil {
		preview.Notes = append(preview.Notes, "Signature rules could not be read: "+rulesErr.Error())
	}
	configured := map[string]SignatureRule{}
	for _, rule := range rules {
		configured[rule.File] = rule
	}
	checks := latestSignatureChecks(u.SignatureJobs(feedID), episodeID)
	// Matches recorded at processing time stand in for rules with no recent check, so the timeline
	// survives restarts and the stored media (which no longer contains a removed clip) still shows it.
	if record != nil {
		recorded := map[string]*EpisodeSignatureResult{}
		for _, segment := range record.Segments {
			if segment.Source != skipSourceSignature {
				continue
			}
			if _, live := checks[segment.Category]; live {
				continue
			}
			result := recorded[segment.Category]
			if result == nil {
				result = &EpisodeSignatureResult{EpisodeID: episodeID, Duration: record.OriginalSeconds}
				recorded[segment.Category] = result
			}
			match := SignatureMatch{Start: segment.Start, End: segment.End}
			if segment.Confidence != nil {
				match.Confidence = *segment.Confidence
			}
			result.Matches = append(result.Matches, match)
		}
		at := record.At
		for file, result := range recorded {
			checks[file] = signatureCheck{result: *result, at: &at}
		}
	}
	for _, rule := range rules {
		status := SkipRuleStatus{Rule: rule}
		if check, ok := checks[rule.File]; ok {
			status.Checked, status.CheckedAt, status.Matches, status.Error = true, check.at, len(check.result.Matches), check.result.Error
		}
		preview.Rules = append(preview.Rules, status)
	}
	files := make([]string, 0, len(checks))
	for file := range checks {
		files = append(files, file)
	}
	sort.Strings(files)
	for _, file := range files {
		check := checks[file]
		if preview.Duration == 0 {
			preview.Duration = check.result.Duration
		}
		rule, isConfigured := configured[file]
		for _, match := range check.result.Matches {
			confidence := match.Confidence
			segment := SkipSegment{
				Source: skipSourceSignature, Category: file, Start: match.Start, End: match.End,
				Confidence: &confidence, Action: SkipActionKeep,
				Reason: "Found by a manual check with a rule that is not in this feed's configuration, so downloads do not remove it.",
			}
			if isConfigured {
				segment.Action = SkipActionRemove
				segment.Reason = fmt.Sprintf("Matches the configured rule %q (%s).", file, describeSignatureAction(rule.Action))
				matched = append(matched, matchedRule{rule: rule, result: audiosig.Result{
					SignatureStart: secondsToDuration(match.Start), SignatureEnd: secondsToDuration(match.End),
					ConfidenceScore: match.Confidence, PeakRatio: match.PeakRatio, MatchFound: true,
				}})
			}
			preview.Segments = append(preview.Segments, segment)
		}
	}

	sort.SliceStable(preview.Segments, func(i, j int) bool { return preview.Segments[i].Start < preview.Segments[j].Start })
	if preview.Duration == 0 {
		for _, segment := range preview.Segments {
			preview.Duration = math.Max(preview.Duration, segment.End)
		}
	}
	if preview.Duration > 0 {
		inputDur := secondsToDuration(preview.Duration)
		var kept time.Duration
		for _, keep := range buildTrimPlan(inputDur, matched, logger) {
			kept += keep.end - keep.start
		}
		preview.FinalSeconds = kept.Seconds()
		preview.RemoveSeconds = preview.Duration - preview.FinalSeconds
	}
	preview.Notes = append(preview.Notes, skipNotes(preview, len(rules))...)
	if recorded := preview.Recorded; recorded != nil {
		for _, source := range recorded.Sources {
			if source.State != "ok" {
				preview.Notes = append(preview.Notes, fmt.Sprintf("When the episode was processed, %s was not usable: %s", source.Source, source.Message))
			}
		}
		if !recorded.Applied && len(preview.Segments) > 0 {
			preview.Notes = append(preview.Notes, "The episode was processed without cutting anything: nothing was selected for removal at that time.")
		}
	}
	return preview, nil
}

type signatureCheck struct {
	result EpisodeSignatureResult
	at     *time.Time
}

// latestSignatureChecks returns, per rule file, the newest check or scan result for an episode.
// jobs must be newest first, as Manager.SignatureJobs returns them.
func latestSignatureChecks(jobs []SignatureJob, episodeID string) map[string]signatureCheck {
	out := map[string]signatureCheck{}
	for _, job := range jobs {
		if job.Kind == SignatureJobApply {
			continue
		}
		if _, seen := out[job.Rule.File]; seen {
			continue
		}
		for _, result := range job.Results {
			if result.EpisodeID != episodeID {
				continue
			}
			at := job.FinishedAt
			if at == nil {
				at = &job.CreatedAt
			}
			out[job.Rule.File] = signatureCheck{result: result, at: at}
			break
		}
	}
	return out
}

func describeSignatureAction(action string) string {
	switch action {
	case "cut_before":
		return "removes everything before the clip"
	case "cut_after":
		return "removes everything after the clip"
	case "remove_segment":
		return "removes the clip itself"
	default:
		return action
	}
}

func secondsToDuration(seconds float64) time.Duration {
	return time.Duration(seconds * float64(time.Second))
}

// skipNotes turns the preview into plain hints about why nothing (or something unexpected) is removed.
func skipNotes(preview SkipPreview, ruleCount int) []string {
	notes := []string{"Times are on the original recording. An episode downloaded with these settings is already trimmed, so its stored file is shorter."}
	if len(preview.Segments) == 0 {
		switch {
		case !preview.SponsorBlock.Enabled && ruleCount == 0:
			notes = append(notes, "No skip source is configured for this feed: turn on SponsorBlock or add a signature rule in the feed's settings.")
		case ruleCount > 0:
			notes = append(notes, "No segments are known yet. Run a check to look for the configured signature clips in this episode.")
		}
	}
	if !preview.SponsorBlock.Enabled && !preview.Silence.Enabled && ruleCount == 0 && len(preview.Segments) == 0 {
		notes = append(notes, "Silence shortening is also available in the feed's settings.")
	}
	for _, rule := range preview.Rules {
		if rule.Error != "" {
			notes = append(notes, fmt.Sprintf("The last check for %q failed: %s", rule.Rule.File, rule.Error))
		} else if rule.Checked && rule.Matches == 0 {
			notes = append(notes, fmt.Sprintf("The last check found no match for %q. If the clip should be there, lower min_score or min_peak_ratio, or the stored file may already be trimmed.", rule.Rule.File))
		}
	}
	return notes
}

func (u *Manager) sponsorBlockSegments(ctx context.Context, videoID string) ([]sponsorblock.Segment, error) {
	c := &u.skipCache
	c.mu.Lock()
	if entry, ok := c.sponsor[videoID]; ok && time.Since(entry.at) < sponsorBlockCacheTTL {
		c.mu.Unlock()
		return entry.segments, nil
	}
	c.mu.Unlock()
	fetch := c.fetch
	if fetch == nil {
		fetch = sponsorblock.NewClient(&http.Client{Timeout: 10 * time.Second}).SkipSegments
	}
	segments, err := fetch(ctx, videoID)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.sponsor == nil {
		c.sponsor = map[string]sponsorBlockCacheEntry{}
	}
	if len(c.sponsor) > 256 {
		c.sponsor = map[string]sponsorBlockCacheEntry{}
	}
	c.sponsor[videoID] = sponsorBlockCacheEntry{at: time.Now(), segments: segments}
	c.mu.Unlock()
	return segments, nil
}

// episodeMediaPath returns the stored media file of an episode when storage is local and it exists.
func (u *Manager) episodeMediaPath(feedConfig *feed.Config, episode *model.Episode) (string, bool) {
	local, ok := u.fs.(*fs.Local)
	if !ok {
		return "", false
	}
	path := filepath.Join(local.RootDir(), feedConfig.ID, feed.EpisodeName(feedConfig, episode))
	if _, err := os.Stat(path); err != nil {
		return "", false
	}
	return path, true
}

// Waveform is a coarse loudness outline of an episode's stored media: peaks in 0..1, evenly spaced
// across Duration seconds.
type Waveform struct {
	// Start is where the outline begins in the media, in seconds; 0 for the whole episode.
	Start    float64   `json:"start"`
	Duration float64   `json:"duration"`
	Peaks    []float64 `json:"peaks"`
}

// EpisodeWaveform decodes an episode's stored media and returns its loudness outline.
func (u *Manager) EpisodeWaveform(ctx context.Context, feedID, episodeID string) (Waveform, error) {
	feedConfig, ok := u.currentFeeds()[feedID]
	if !ok {
		return Waveform{}, errors.Wrapf(model.ErrNotFound, "feed %q", feedID)
	}
	episode, err := u.db.GetEpisode(ctx, feedID, episodeID)
	if err != nil {
		return Waveform{}, errors.Wrapf(err, "episode %q", episodeID)
	}
	path, ok := u.episodeMediaPath(feedConfig, episode)
	if !ok {
		return Waveform{}, errors.Wrap(model.ErrNotFound, "the episode's media is not available on local storage")
	}
	info, err := os.Stat(path)
	if err != nil {
		return Waveform{}, err
	}
	key := fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())

	c := &u.skipCache
	c.mu.Lock()
	for _, entry := range c.waveforms {
		if entry.key == key {
			c.mu.Unlock()
			return Waveform{Duration: entry.duration, Peaks: entry.peaks}, nil
		}
	}
	c.mu.Unlock()

	waveform, err := computeWaveform(ctx, path)
	if err != nil {
		return Waveform{}, err
	}
	c.mu.Lock()
	c.waveforms = append(c.waveforms, waveformCacheEntry{key: key, duration: waveform.Duration, peaks: waveform.Peaks})
	if len(c.waveforms) > waveformCacheSize {
		c.waveforms = c.waveforms[1:]
	}
	c.mu.Unlock()
	return waveform, nil
}

// computeWaveform streams the media through ffmpeg at a low sample rate and keeps the peak of each
// half second, then merges those into at most waveformMaxPoints evenly sized buckets.
func computeWaveform(ctx context.Context, path string) (Waveform, error) {
	rc, stderr, cmd, err := audiosig.FFmpegDecoder(ctx, path, waveformSampleRate, 0, 0)
	if err != nil {
		return Waveform{}, err
	}
	defer rc.Close()

	perWindow := int(float64(waveformSampleRate) * waveformWindow.Seconds())
	var windows []float64
	var peak float64
	count := 0
	buf := make([]byte, 16*1024)
	var carry []byte
	for {
		n, readErr := rc.Read(buf)
		data := append(carry, buf[:n]...)
		usable := len(data) &^ 1
		for i := 0; i < usable; i += 2 {
			sample := math.Abs(float64(int16(uint16(data[i])|uint16(data[i+1])<<8))) / 32768
			if sample > peak {
				peak = sample
			}
			count++
			if count == perWindow {
				windows = append(windows, peak)
				peak, count = 0, 0
			}
		}
		carry = append([]byte(nil), data[usable:]...)
		if readErr != nil {
			if readErr != io.EOF {
				return Waveform{}, readErr
			}
			break
		}
	}
	if count > 0 {
		windows = append(windows, peak)
	}
	if err := cmd.Wait(); err != nil && ctx.Err() == nil {
		return Waveform{}, fmt.Errorf("could not decode the episode: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	if len(windows) == 0 {
		return Waveform{}, errors.New("the episode has no audio to draw")
	}
	duration := float64(len(windows)) * waveformWindow.Seconds()
	points := windows
	if len(windows) > waveformMaxPoints {
		points = make([]float64, waveformMaxPoints)
		for i, value := range windows {
			bucket := i * waveformMaxPoints / len(windows)
			if value > points[bucket] {
				points[bucket] = value
			}
		}
	}
	// Round to two decimals to keep the response small.
	for i, value := range points {
		points[i] = math.Round(value*100) / 100
	}
	return Waveform{Duration: duration, Peaks: points}, nil
}
