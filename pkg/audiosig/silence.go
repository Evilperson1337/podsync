package audiosig

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SilentRange is a stretch of audio quieter than the detection threshold.
type SilentRange struct {
	Start time.Duration
	End   time.Duration
}

// Duration returns the length of the range.
func (r SilentRange) Duration() time.Duration { return r.End - r.Start }

// DetectSilence finds stretches of at least minDuration whose level stays below thresholdDB (a
// negative number such as -40) using ffmpeg's silencedetect filter. Ranges are returned in time
// order. A silence that runs to the end of the input is reported up to the input's length.
func DetectSilence(ctx context.Context, inputPath string, thresholdDB float64, minDuration time.Duration) ([]SilentRange, error) {
	if err := EnsureFFmpegAvailable(ctx); err != nil {
		return nil, err
	}
	filter := fmt.Sprintf("silencedetect=noise=%gdB:d=%.3f", thresholdDB, minDuration.Seconds())
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-v", "info", "-i", inputPath, "-vn", "-af", filter, "-f", "null", "-")
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("silence detection failed: %w (%s)", err, lastLine(string(output)))
	}
	return ParseSilenceDetect(string(output)), nil
}

var (
	silenceStartPattern = regexp.MustCompile(`silence_start: (-?\d+(?:\.\d+)?)`)
	silenceEndPattern   = regexp.MustCompile(`silence_end: (-?\d+(?:\.\d+)?)`)
	durationPattern     = regexp.MustCompile(`Duration: (\d+):(\d{2}):(\d{2}(?:\.\d+)?)`)
)

// ParseSilenceDetect extracts silent ranges from ffmpeg's silencedetect log output.
func ParseSilenceDetect(output string) []SilentRange {
	var (
		ranges  []SilentRange
		open    bool
		start   time.Duration
		total   time.Duration
		seconds = func(text string) time.Duration {
			value, _ := strconv.ParseFloat(text, 64)
			return time.Duration(value * float64(time.Second))
		}
	)
	if m := durationPattern.FindStringSubmatch(output); m != nil {
		hours, _ := strconv.Atoi(m[1])
		minutes, _ := strconv.Atoi(m[2])
		total = time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute + seconds(m[3])
	}
	for _, line := range strings.Split(output, "\n") {
		if m := silenceStartPattern.FindStringSubmatch(line); m != nil {
			start, open = seconds(m[1]), true
			if start < 0 {
				start = 0
			}
			continue
		}
		if m := silenceEndPattern.FindStringSubmatch(line); m != nil && open {
			if end := seconds(m[1]); end > start {
				ranges = append(ranges, SilentRange{Start: start, End: end})
			}
			open = false
		}
	}
	if open && total > start {
		ranges = append(ranges, SilentRange{Start: start, End: total})
	}
	return ranges
}

func lastLine(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.LastIndex(text, "\n"); i >= 0 {
		return text[i+1:]
	}
	return text
}
