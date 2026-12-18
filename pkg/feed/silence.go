package feed

import (
	"time"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/configschema"
)

// Defaults for SilenceTrim values left unset.
const (
	DefaultSilenceMinSeconds  = 5.0
	DefaultSilenceThresholdDB = -40.0
	DefaultSilenceKeepSeconds = 0.5
)

// SilenceTrim shortens long silent stretches: each silence of at least MinSeconds is cut down to
// KeepSeconds on either side, so speech is never clipped and the pause stays natural.
type SilenceTrim struct {
	Enabled     bool   `toml:"enabled" doc:"Shorten long silences in episodes of this feed."`
	MinSeconds  Number `toml:"min_seconds" doc:"Only silences at least this long are shortened (default 5)."`
	ThresholdDB Number `toml:"threshold_db" doc:"Audio quieter than this level, in dB, counts as silence; it must be negative (default -40)."`
	KeepSeconds Number `toml:"keep_seconds" doc:"Silence kept on each side of a cut so speech is not clipped (default 0.5)."`
}

// Resolved returns the settings with defaults applied.
func (s SilenceTrim) Resolved() (minDuration time.Duration, thresholdDB float64, keep time.Duration) {
	minSeconds, threshold, keepSeconds := float64(s.MinSeconds), float64(s.ThresholdDB), float64(s.KeepSeconds)
	if minSeconds <= 0 {
		minSeconds = DefaultSilenceMinSeconds
	}
	if threshold == 0 {
		threshold = DefaultSilenceThresholdDB
	}
	if keepSeconds == 0 {
		keepSeconds = DefaultSilenceKeepSeconds
	}
	return time.Duration(minSeconds * float64(time.Second)), threshold, time.Duration(keepSeconds * float64(time.Second))
}

// Validate checks the settings; paths are the option's location for error messages.
func (s SilenceTrim) Validate(path ...string) error {
	at := func(err error, field string) error {
		return configschema.NewFieldError(err, append(append([]string{}, path...), field)...)
	}
	switch {
	case s.MinSeconds < 0:
		return at(errors.New("min_seconds must not be negative"), "min_seconds")
	case s.ThresholdDB > 0 || s.ThresholdDB < -120:
		return at(errors.Errorf("threshold_db %g must be between -120 and 0", float64(s.ThresholdDB)), "threshold_db")
	case s.KeepSeconds < 0:
		return at(errors.New("keep_seconds must not be negative"), "keep_seconds")
	}
	return nil
}
