package audiosig

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSilenceDetect(t *testing.T) {
	output := `  Duration: 00:01:30.50, start: 0.000000, bitrate: 128 kb/s
[silencedetect @ 0x1] silence_start: 10.5
[silencedetect @ 0x1] silence_end: 18.25 | silence_duration: 7.75
[silencedetect @ 0x1] silence_start: 80
`
	ranges := ParseSilenceDetect(output)
	require.Len(t, ranges, 2)
	assert.Equal(t, SilentRange{Start: 10500 * time.Millisecond, End: 18250 * time.Millisecond}, ranges[0])
	assert.Equal(t, 80*time.Second, ranges[1].Start)
	assert.Equal(t, 90500*time.Millisecond, ranges[1].End, "a silence that runs to the end is closed at the input's length")
	assert.Equal(t, 7750*time.Millisecond, ranges[0].Duration())
	assert.Empty(t, ParseSilenceDetect("nothing here"))
}

func TestDetectSilenceFindsGap(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	path := filepath.Join(t.TempDir(), "gap.wav")
	// 3s tone, 6s silence, 3s tone.
	out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-nostdin",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-filter_complex", "[0:a][1:a][2:a]concat=n=3:v=0:a=1[o]", "-map", "[o]", path).CombinedOutput()
	require.NoError(t, err, string(out))

	ranges, err := DetectSilence(context.Background(), path, -40, 2*time.Second)
	require.NoError(t, err)
	require.Len(t, ranges, 1)
	assert.InDelta(t, 3, ranges[0].Start.Seconds(), 0.2)
	assert.InDelta(t, 9, ranges[0].End.Seconds(), 0.2)

	none, err := DetectSilence(context.Background(), path, -40, 10*time.Second)
	require.NoError(t, err)
	assert.Empty(t, none, "a silence shorter than the minimum is ignored")
}
