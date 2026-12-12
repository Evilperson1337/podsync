package update

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/audiosig"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

type matchedRule struct {
	rule   SignatureRule
	result audiosig.Result
}

// trimEpisodeIfSignatureFound detects configured trim segments and applies them in one trim plan.
// Inputs:
// - ctx: context for cancellation.
// - feedConfig: feed configuration (uses feed ID for signature directory).
// - episode: episode metadata.
// - source: reader for downloaded episode file.
// Outputs:
// - reader: original or trimmed reader for upload.
// - cleanup: optional cleanup for temp files.
// - err: error if trimming fails.
// Example usage:
//
//	reader, cleanup, err := u.trimEpisodeIfSignatureFound(ctx, feedConfig, episode, tempFile)
//
// Notes: Returns original source if no signature file found.
func (u *Manager) trimEpisodeIfSignatureFound(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, source io.Reader) (io.Reader, func(), error) {
	reader, cleanup, _, err := u.trimEpisodeWithRecord(ctx, feedConfig, episode, source)
	return reader, cleanup, err
}

// trimEpisodeWithRecord is trimEpisodeIfSignatureFound that also returns a record of what the skip
// sources found and what was cut, for persisting on the episode. The record is nil when no skip
// source applies to the feed.
func (u *Manager) trimEpisodeWithRecord(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, source io.Reader) (io.Reader, func(), *model.TrimRecord, error) {
	reader, cleanup, record, err := u.trimEpisode(ctx, feedConfig, episode, source)
	if err == nil && record != nil {
		logTrimReport(log.WithFields(log.Fields{"feed_id": feedConfig.ID, "episode_id": episode.ID}), feed.EpisodeName(feedConfig, episode), episode, record)
	}
	return reader, cleanup, record, err
}

func (u *Manager) trimEpisode(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, source io.Reader) (io.Reader, func(), *model.TrimRecord, error) {
	if episode == nil || feedConfig == nil {
		return source, nil, nil, nil
	}
	if u.sigDir == "" && len(feedConfig.SignatureRules) == 0 && !feedConfig.Custom.SponsorBlockConfig().Enabled && !feedConfig.Silence.Enabled {
		return source, nil, nil, nil
	}
	logger := log.WithFields(log.Fields{"feed_id": feedConfig.ID, "episode_id": episode.ID, "signatures_root": u.sigDir})

	inputPath, inputBytes, inputCleanup, reusedSource, err := materializeTrimInput(source)
	if err != nil {
		return nil, nil, nil, err
	}
	logger.WithFields(log.Fields{"input_path": inputPath, "input_bytes": inputBytes, "reused_source": reusedSource}).Info("[trim] Prepared source media for trim planning")

	record := &model.TrimRecord{At: time.Now().UTC()}
	matches, inputDur, err := u.collectTrimMatches(ctx, feedConfig, episode, inputPath, record, logger)
	if err != nil {
		if inputCleanup != nil {
			inputCleanup()
		}
		return nil, nil, nil, err
	}
	if inputDur <= 0 {
		inputDur = resultDurationOrZero(ctx, inputPath, logger)
	}
	record.OriginalSeconds, record.FinalSeconds = inputDur.Seconds(), inputDur.Seconds()
	if len(matches) == 0 {
		logger.WithField("input_bytes", inputBytes).Info("[trim] No trim operations configured or matched; skipping trim")
		if reusedSource {
			return source, inputCleanup, record, nil
		}
		file, err := os.Open(inputPath)
		if err != nil {
			if inputCleanup != nil {
				inputCleanup()
			}
			return nil, nil, nil, fmt.Errorf("open input: %w", err)
		}
		cleanup := func() {
			_ = file.Close()
			if inputCleanup != nil {
				inputCleanup()
			}
		}
		return file, cleanup, record, nil
	}

	logger.WithFields(log.Fields{"matched_rules": len(matches), "input_bytes": inputBytes, "input_duration": inputDur}).Info("[trim] Applying planned trim rules")
	if inputDur > 0 {
		var kept time.Duration
		for _, keep := range buildTrimPlan(inputDur, matches, logger) {
			kept += keep.end - keep.start
		}
		record.FinalSeconds = kept.Seconds()
	}
	extension := filepath.Ext(feed.EpisodeName(feedConfig, episode))
	newInput, newCleanup, err := u.applyMatchedRules(ctx, inputPath, inputDur, matches, extension, logger)
	if err != nil {
		if inputCleanup != nil {
			inputCleanup()
		}
		return nil, nil, nil, err
	}
	record.Applied = newInput != inputPath
	if !record.Applied {
		// The plan was not carried out (for example, it would have removed everything).
		record.FinalSeconds = record.OriginalSeconds
		for i := range record.Segments {
			record.Segments[i].Removed = false
			record.Segments[i].Reason = "Not removed: the trim plan was skipped."
		}
	}
	file, err := os.Open(newInput)
	if err != nil {
		newCleanup()
		if inputCleanup != nil {
			inputCleanup()
		}
		return nil, nil, nil, fmt.Errorf("open final input: %w", err)
	}
	cleanup := func() {
		_ = file.Close()
		newCleanup()
		if inputCleanup != nil {
			inputCleanup()
		}
	}
	return file, cleanup, record, nil
}

func materializeTrimInput(source io.Reader) (string, int64, func(), bool, error) {
	if named, ok := source.(interface{ Name() string }); ok {
		path := named.Name()
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, info.Size(), nil, true, nil
		}
	}
	tmpIn, err := os.CreateTemp("", "podsync-episode-*.bin")
	if err != nil {
		return "", 0, nil, false, fmt.Errorf("create temp input: %w", err)
	}
	inputBytes, err := io.Copy(tmpIn, source)
	if err != nil {
		_ = tmpIn.Close()
		_ = os.Remove(tmpIn.Name())
		return "", 0, nil, false, fmt.Errorf("write temp input: %w", err)
	}
	if err := tmpIn.Close(); err != nil {
		_ = os.Remove(tmpIn.Name())
		return "", 0, nil, false, fmt.Errorf("close temp input: %w", err)
	}
	cleanup := func() {
		_ = os.Remove(tmpIn.Name())
	}
	return tmpIn.Name(), inputBytes, cleanup, false, nil
}

func (u *Manager) collectTrimMatches(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, inputPath string, record *model.TrimRecord, logger log.FieldLogger) ([]matchedRule, time.Duration, error) {
	var (
		matches  []matchedRule
		inputDur time.Duration
	)

	signatureMatches, signatureDur, err := u.collectSignatureMatches(ctx, feedConfig, inputPath, record, logger)
	if err != nil {
		return nil, 0, err
	}
	if signatureDur > 0 {
		inputDur = signatureDur
	}
	matches = append(matches, signatureMatches...)

	sponsorMatches, err := u.collectSponsorBlockMatches(ctx, feedConfig, episode, record, logger)
	if err != nil {
		return nil, 0, err
	}
	matches = append(matches, sponsorMatches...)

	silenceMatches, silenceDur, err := u.collectSilenceMatches(ctx, feedConfig, inputPath, record, logger)
	if err != nil {
		return nil, 0, err
	}
	if inputDur == 0 {
		inputDur = silenceDur
	}
	matches = append(matches, silenceMatches...)

	return matches, inputDur, nil
}

// Default signature match thresholds; rules may override them.
const (
	defaultSignatureMinScore     = 0.6
	defaultSignatureMinPeakRatio = 1.2
)

// signatureDetectionConfig is the detection configuration used for every signature search, both
// while downloading and from the admin interface, so a clip verified there matches the same way.
func signatureDetectionConfig() audiosig.Config {
	return audiosig.Config{
		CoarseSampleRate: 4000,
		RefineSampleRate: 11025,
		EnvFPS:           25,
		RefineEnvFPS:     25,
		Margin:           15 * time.Second,
		FinalMargin:      750 * time.Millisecond,
		ExtraPad:         0,
		TopK:             5,
		MinScore:         defaultSignatureMinScore,
		MinPeakRatio:     defaultSignatureMinPeakRatio,
	}
}

func (u *Manager) collectSignatureMatches(ctx context.Context, feedConfig *feed.Config, inputPath string, record *model.TrimRecord, logger log.FieldLogger) ([]matchedRule, time.Duration, error) {
	rules, source, rulesJSONIgnored, err := LoadFeedSignatureRules(u.sigDir, feedConfig)
	if err != nil {
		return nil, 0, err
	}
	if rulesJSONIgnored {
		logger.WithField("rules_path", SignatureRulesPath(u.sigDir, feedConfig.ID)).Warn("[trim] rules.json ignored because signature_rules are configured for this feed")
	}
	if len(rules) == 0 {
		logger.Info("[trim] No signature trim rules configured")
		return nil, 0, nil
	}
	logger.WithFields(log.Fields{"rules_source": source, "rules": len(rules)}).Info("[trim] Loaded signature trim rules")

	cfg := signatureDetectionConfig()
	logger = logger.WithField("input", inputPath)
	logger.Debug("[trim] Signature detection started")

	// The episode is decoded once, on first use, and shared by every rule.
	var analysis *audiosig.InputAnalysis
	var detected []matchedRule
	for idx, rule := range rules {
		ruleLogger := logger.WithFields(log.Fields{"rule_index": idx, "rule_file": rule.File, "rule_action": rule.Action, "rules_source": source})
		if err := rule.Validate(); err != nil {
			ruleLogger.WithError(err).Warn("[trim] Invalid signature rule; skipping")
			recordTrimSource(record, model.TrimSource{Source: "signature", State: "error", Message: rule.File + ": invalid rule: " + err.Error()})
			continue
		}
		sigPath := SignatureFilePath(u.sigDir, feedConfig.ID, rule.File)
		if sigPath == "" {
			ruleLogger.Warn("[trim] Relative signature file but no signatures root is configured; skipping rule")
			continue
		}
		ruleLogger = ruleLogger.WithField("signature", sigPath)
		if info, err := os.Stat(sigPath); err != nil {
			if os.IsNotExist(err) {
				ruleLogger.Warn("[trim] Signature file missing; skipping rule")
				recordTrimSource(record, model.TrimSource{Source: "signature", State: "error", Message: rule.File + ": the signature file is missing"})
				continue
			}
			return nil, 0, fmt.Errorf("stat signature file: %w", err)
		} else if info.Size() == 0 {
			ruleLogger.Warn("[trim] Signature file empty; skipping rule")
			recordTrimSource(record, model.TrimSource{Source: "signature", State: "error", Message: rule.File + ": the signature file is empty"})
			continue
		}
		maxMatches := rule.MaxMatchCount()
		ruleLogger.WithFields(log.Fields{
			"rule_pre":            rule.PreSeconds,
			"rule_post":           rule.PostSeconds,
			"rule_max_matches":    maxMatches,
			"rule_min_score":      rule.MinScore,
			"rule_min_peak_ratio": rule.MinPeakRatio,
		}).Debug("[trim] Evaluating trim rule")

		if analysis == nil {
			if analysis, err = audiosig.AnalyzeInput(ctx, inputPath, cfg); err != nil {
				return nil, 0, fmt.Errorf("signature analysis failed: %w", err)
			}
		}
		ruleAnalysis := analysis.WithThresholds(float64(rule.MinScore), float64(rule.MinPeakRatio))
		results, err := detectRule(ctx, ruleAnalysis, sigPath, maxMatches)
		if err != nil {
			return nil, 0, fmt.Errorf("signature detect failed: %w", err)
		}
		recordTrimSource(record, model.TrimSource{Source: "signature", State: "ok", Message: rule.File, Found: len(results)})
		if len(results) == 0 {
			ruleLogger.Debug("[trim] Signature not detected for rule")
			continue
		}
		for _, result := range results {
			confidence := result.ConfidenceScore
			recordTrimSegment(record, model.TrimSegment{
				Source: "signature", Category: rule.File, Start: result.SignatureStart.Seconds(), End: result.SignatureEnd.Seconds(),
				Confidence: &confidence, Removed: true, Reason: fmt.Sprintf("Matches the configured rule %q (%s).", rule.File, describeSignatureAction(rule.Action)),
			})
			ruleLogger.WithFields(log.Fields{
				"signature_start": result.SignatureStart,
				"signature_end":   result.SignatureEnd,
				"split_at":        result.SplitAt,
				"confidence":      result.ConfidenceScore,
			}).Info("[trim] Signature match found")
			detected = append(detected, matchedRule{rule: rule, result: result})
		}
	}
	if len(detected) == 0 {
		logger.Info("[trim] No matching signature trim rules found")
	}
	var inputDur time.Duration
	if analysis != nil {
		inputDur = analysis.Duration()
	}
	return detected, inputDur, nil
}

// detectRule returns the matched occurrences of one signature: the single best match by default,
// or up to maxMatches occurrences when the rule asks for more.
func detectRule(ctx context.Context, analysis *audiosig.InputAnalysis, sigPath string, maxMatches int) ([]audiosig.Result, error) {
	if maxMatches > 1 {
		return analysis.DetectAll(ctx, sigPath, maxMatches)
	}
	result, err := analysis.Detect(ctx, sigPath)
	if err != nil || !result.MatchFound {
		return nil, err
	}
	return []audiosig.Result{result}, nil
}

func (u *Manager) collectSponsorBlockMatches(ctx context.Context, feedConfig *feed.Config, episode *model.Episode, record *model.TrimRecord, logger log.FieldLogger) ([]matchedRule, error) {
	config := feedConfig.Custom.SponsorBlockConfig()
	if !config.Enabled {
		return nil, nil
	}
	logger.WithFields(log.Fields{"feed_id": feedConfig.ID, "categories": config.Categories, "min_votes": config.MinVotes}).Info("SponsorBlock enabled for feed")
	plan := u.planSponsorBlock(ctx, config, episode, originalSeconds(episode))
	if plan.State != sponsorBlockOK {
		logger.WithField("state", plan.State).Warn("SponsorBlock unavailable; continuing without SponsorBlock trimming: " + plan.Message)
		recordTrimSource(record, model.TrimSource{Source: "sponsorblock", State: plan.State, Message: plan.Message})
		return nil, nil
	}
	recordTrimSource(record, model.TrimSource{Source: "sponsorblock", State: "ok", Found: len(plan.Segments), Selected: append([]string{}, config.Categories...)})
	var removeRanges []timeRange
	for _, planned := range plan.Segments {
		segment := planned.Segment
		recordTrimSegment(record, model.TrimSegment{
			Source: "sponsorblock", Category: segment.Category, Start: segment.Start.Seconds(), End: segment.End.Seconds(),
			Removed: planned.Removed, Reason: planned.Reason,
		})
		if planned.Removed {
			removeRanges = append(removeRanges, timeRange{start: segment.Start, end: segment.End})
		}
	}
	logger.WithFields(log.Fields{"segments": len(plan.Segments), "removed": len(removeRanges)}).Info("SponsorBlock segments selected for trimming")
	merged := mergeRanges(removeRanges)
	result := make([]matchedRule, 0, len(merged))
	for _, remove := range merged {
		result = append(result, matchedRule{
			rule:   SignatureRule{Action: "remove_segment"},
			result: audiosig.Result{SignatureStart: remove.start, SignatureEnd: remove.end},
		})
	}
	return result, nil
}

// minSilenceCut is the shortest stretch worth cutting after the kept padding is taken off.
const (
	minSilenceCut = 250 * time.Millisecond
	// maxSilenceCuts bounds how many silences are cut from one episode.
	maxSilenceCuts = 200
)

// silenceCuts turns detected silences into the ranges to remove: each silence loses everything but
// keep on either side, and what is left must still be worth cutting.
func silenceCuts(silences []audiosig.SilentRange, keep time.Duration) []timeRange {
	var cuts []timeRange
	for _, silence := range silences {
		start, end := silence.Start+keep, silence.End-keep
		if end-start >= minSilenceCut {
			cuts = append(cuts, timeRange{start: start, end: end})
		}
	}
	return cuts
}

// collectSilenceMatches finds long silences when the feed asks for them to be shortened.
func (u *Manager) collectSilenceMatches(ctx context.Context, feedConfig *feed.Config, inputPath string, record *model.TrimRecord, logger log.FieldLogger) ([]matchedRule, time.Duration, error) {
	if !feedConfig.Silence.Enabled {
		return nil, 0, nil
	}
	minDuration, thresholdDB, keep := feedConfig.Silence.Resolved()
	silences, err := audiosig.DetectSilence(ctx, inputPath, thresholdDB, minDuration)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		logger.WithError(err).Warn("[trim] Silence detection failed; continuing without it")
		recordTrimSource(record, model.TrimSource{Source: "silence", State: "error", Message: err.Error()})
		return nil, 0, nil
	}
	// Every cut is a separate ffmpeg pass, so only the longest silences are cut when there are many.
	type candidate struct {
		index int
		cut   timeRange
	}
	var candidates []candidate
	for i, silence := range silences {
		if cut := silenceCuts([]audiosig.SilentRange{silence}, keep); len(cut) > 0 {
			candidates = append(candidates, candidate{index: i, cut: cut[0]})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].cut.end-candidates[i].cut.start > candidates[j].cut.end-candidates[j].cut.start
	})
	if len(candidates) > maxSilenceCuts {
		candidates = candidates[:maxSilenceCuts]
	}
	chosen := map[int]timeRange{}
	var cuts []timeRange
	for _, c := range candidates {
		chosen[c.index] = c.cut
		cuts = append(cuts, c.cut)
	}
	recordTrimSource(record, model.TrimSource{Source: "silence", State: "ok", Found: len(silences)})
	matches := make([]matchedRule, 0, len(cuts))
	for i, silence := range silences {
		_, removed := chosen[i]
		reason := fmt.Sprintf("Silence of %.1fs, shortened to keep %.1fs on each side.", silence.Duration().Seconds(), keep.Seconds())
		switch {
		case !removed && len(silenceCuts([]audiosig.SilentRange{silence}, keep)) == 0:
			reason = fmt.Sprintf("Silence of %.1fs is too short to cut once %.1fs is kept on each side.", silence.Duration().Seconds(), keep.Seconds())
		case !removed:
			reason = fmt.Sprintf("Silence of %.1fs was not cut: only the %d longest silences are cut per episode.", silence.Duration().Seconds(), maxSilenceCuts)
		}
		recordTrimSegment(record, model.TrimSegment{Source: "silence", Category: "silence", Start: silence.Start.Seconds(), End: silence.End.Seconds(), Removed: removed, Reason: reason})
	}
	for _, cut := range cuts {
		matches = append(matches, matchedRule{rule: SignatureRule{Action: "remove_segment"}, result: audiosig.Result{SignatureStart: cut.start, SignatureEnd: cut.end}})
	}
	logger.WithFields(log.Fields{"silences": len(silences), "cuts": len(cuts)}).Info("[trim] Silence detection finished")
	return matches, 0, nil
}

func recordTrimSource(record *model.TrimRecord, source model.TrimSource) {
	if record != nil {
		record.Sources = append(record.Sources, source)
	}
}

func recordTrimSegment(record *model.TrimRecord, segment model.TrimSegment) {
	if record != nil {
		record.Segments = append(record.Segments, segment)
	}
}

var rumbleVideoIDPattern = regexp.MustCompile(`/v([a-z0-9]+)`)

func sponsorBlockVideoID(episode *model.Episode) string {
	if episode == nil {
		return ""
	}
	if strings.TrimSpace(episode.ID) != "" {
		return strings.TrimSpace(episode.ID)
	}
	if episode.VideoURL == "" {
		return ""
	}
	matches := rumbleVideoIDPattern.FindStringSubmatch(strings.ToLower(episode.VideoURL))
	if len(matches) < 2 {
		return ""
	}
	return "v" + matches[1]
}
