package audiosig

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// WindowEnvelope decodes duration of the input starting at start and returns its loudness envelope,
// the form FindRepeats works on. A zero duration reads to the end of the input.
func WindowEnvelope(ctx context.Context, inputPath string, start, duration time.Duration, cfg EnvelopeConfig) (EnvelopeStats, error) {
	rc, stderr, cmd, err := FFmpegDecoder(ctx, inputPath, cfg.SampleRate, start, duration)
	if err != nil {
		return EnvelopeStats{}, err
	}
	stats, readErr := EnvelopeStream(rc, cfg)
	_ = rc.Close()
	waitErr := cmd.Wait()
	if readErr != nil {
		return EnvelopeStats{}, readErr
	}
	if waitErr != nil && ctx.Err() == nil {
		return EnvelopeStats{}, fmt.Errorf("could not decode %s: %w: %s", inputPath, waitErr, strings.TrimSpace(stderr.String()))
	}
	return stats, ctx.Err()
}

// ExtractClip writes duration of the input, starting at start, to outputPath as mono 22.05 kHz WAV,
// the form signature clips are stored in.
func ExtractClip(ctx context.Context, inputPath, outputPath string, start, duration time.Duration) error {
	if err := EnsureFFmpegAvailable(ctx); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-nostdin", "-v", "error",
		"-ss", formatFFmpegTime(start), "-i", inputPath, "-t", formatFFmpegTime(duration),
		"-vn", "-ac", "1", "-ar", "22050", outputPath)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("could not extract the clip: %w (%s)", err, strings.TrimSpace(string(output)))
	}
	return nil
}
