package update

import (
	"fmt"
	"sort"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/model"
)

// Tones of a report line: "ok" for something that was cut, "info" for neutral findings and "warn" for
// a source that could not be used or a segment that was found but kept.
const (
	ReportOK   = "ok"
	ReportInfo = "info"
	ReportWarn = "warn"
)

// ReportLine is one plain-language statement about how an episode was processed.
type ReportLine struct {
	// Source is "sponsorblock", "signature", "silence" or "result".
	Source string `json:"source"`
	Tone   string `json:"tone"`
	Text   string `json:"text"`
}

func reportClock(seconds float64) string {
	total := int(seconds + 0.5)
	h, m, s := total/3600, (total%3600)/60, total%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func reportRanges(segments []model.TrimSegment) string {
	parts := make([]string, 0, len(segments))
	for _, segment := range segments {
		parts = append(parts, reportClock(segment.Start)+"–"+reportClock(segment.End))
	}
	return strings.Join(parts, ", ")
}

// TrimReport describes, in plain sentences, what each skip source found for an episode when its media
// was processed and what was cut: "intro found, trimming", "outro not found", and so on. file is the
// episode's media file name and episodeID the video ID SponsorBlock was asked about.
func TrimReport(file, episodeID string, record *model.TrimRecord) []ReportLine {
	if record == nil {
		return nil
	}
	var lines []ReportLine
	add := func(source, tone, format string, args ...interface{}) {
		lines = append(lines, ReportLine{Source: source, Tone: tone, Text: fmt.Sprintf(format, args...)})
	}
	bySource := map[string][]model.TrimSegment{}
	for _, segment := range record.Segments {
		bySource[segment.Source] = append(bySource[segment.Source], segment)
	}

	for _, source := range record.Sources {
		switch source.Source {
		case "sponsorblock":
			if source.State != "ok" {
				add("sponsorblock", ReportWarn, "SponsorBlock was not used for '%s': %s", file, source.Message)
				continue
			}
			add("sponsorblock", ReportInfo, "Looked up SponsorBlock for '%s' (video ID %s)", file, episodeID)
			lines = append(lines, sponsorBlockLines(source, bySource["sponsorblock"])...)
		case "signature":
			if source.State != "ok" {
				add("signature", ReportWarn, "Signature rule skipped: %s", source.Message)
				continue
			}
			var matches []model.TrimSegment
			for _, segment := range bySource["signature"] {
				if segment.Category == source.Message {
					matches = append(matches, segment)
				}
			}
			if len(matches) == 0 {
				add("signature", ReportInfo, "Signature '%s' not found in '%s'", source.Message, file)
				continue
			}
			for _, match := range matches {
				confidence := ""
				if match.Confidence != nil {
					confidence = fmt.Sprintf(" (confidence %.0f%%)", *match.Confidence*100)
				}
				action, tone := "trimming", ReportOK
				if !match.Removed {
					action, tone = "kept", ReportWarn
				}
				add("signature", tone, "Signature '%s' found at %s%s, %s. %s", match.Category, reportRanges([]model.TrimSegment{match}), confidence, action, match.Reason)
			}
		case "silence":
			if source.State != "ok" {
				add("silence", ReportWarn, "Silence detection failed: %s", source.Message)
				continue
			}
			silences := bySource["silence"]
			if len(silences) == 0 {
				add("silence", ReportInfo, "No long silences found in '%s'", file)
				continue
			}
			shortened := 0
			for _, silence := range silences {
				if silence.Removed {
					shortened++
				}
			}
			tone := ReportOK
			if shortened == 0 {
				tone = ReportInfo
			}
			add("silence", tone, "Found %d silence%s in '%s', shortened %d (%s)", len(silences), plural(len(silences)), file, shortened, reportRanges(silences))
		}
	}

	removed := false
	for _, segment := range record.Segments {
		removed = removed || segment.Removed
	}
	switch {
	case record.Applied && record.OriginalSeconds > 0:
		add("result", ReportOK, "Cut %s from '%s' (%s → %s)", reportClock(record.OriginalSeconds-record.FinalSeconds), file, reportClock(record.OriginalSeconds), reportClock(record.FinalSeconds))
	case record.Applied:
		add("result", ReportOK, "Cut '%s'", file)
	case removed:
		add("result", ReportWarn, "Nothing was cut from '%s': the trim was skipped", file)
	default:
		add("result", ReportInfo, "Nothing to cut in '%s'", file)
	}
	return lines
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// sponsorBlockLines reports each category: found and cut, found but kept, or not found.
func sponsorBlockLines(source model.TrimSource, segments []model.TrimSegment) []ReportLine {
	var lines []ReportLine
	byCategory := map[string][]model.TrimSegment{}
	for _, segment := range segments {
		byCategory[segment.Category] = append(byCategory[segment.Category], segment)
	}
	selected := map[string]bool{}
	categories := append([]string{}, source.Selected...)
	for _, category := range source.Selected {
		selected[category] = true
	}
	var extra []string
	for category := range byCategory {
		if !selected[category] {
			extra = append(extra, category)
		}
	}
	sort.Strings(extra)
	categories = append(categories, extra...)

	if len(segments) == 0 && len(source.Selected) == 0 {
		return []ReportLine{{Source: "sponsorblock", Tone: ReportInfo, Text: "SponsorBlock has no segments for this video"}}
	}
	for _, category := range categories {
		found := byCategory[category]
		switch {
		case len(found) == 0:
			lines = append(lines, ReportLine{Source: "sponsorblock", Tone: ReportInfo, Text: category + " not found"})
		case !selected[category] && len(source.Selected) > 0:
			lines = append(lines, ReportLine{Source: "sponsorblock", Tone: ReportInfo, Text: fmt.Sprintf("%s found at %s, not selected for removal, kept", category, reportRanges(found))})
		default:
			var cut, kept []model.TrimSegment
			for _, segment := range found {
				if segment.Removed {
					cut = append(cut, segment)
				} else {
					kept = append(kept, segment)
				}
			}
			if len(cut) > 0 {
				lines = append(lines, ReportLine{Source: "sponsorblock", Tone: ReportOK, Text: fmt.Sprintf("%s found at %s, trimming", category, reportRanges(cut))})
			}
			for _, segment := range kept {
				lines = append(lines, ReportLine{Source: "sponsorblock", Tone: ReportWarn, Text: fmt.Sprintf("%s found at %s but kept: %s", category, reportRanges([]model.TrimSegment{segment}), segment.Reason)})
			}
		}
	}
	return lines
}

// logTrimReport writes the report to the log, one line per statement, so it shows up with the raw
// events.
func logTrimReport(logger log.FieldLogger, file string, episode *model.Episode, record *model.TrimRecord) {
	for _, line := range TrimReport(file, episode.ID, record) {
		entry := logger.WithField("report", line.Source)
		switch line.Tone {
		case ReportWarn:
			entry.Warn("[trim] " + line.Text)
		default:
			entry.Info("[trim] " + line.Text)
		}
	}
}
