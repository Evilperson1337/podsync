package signal

import (
	"fmt"
	"time"
)

// Settings are the management-owned Signal Desk delivery settings. Quiet hours
// use UTC minutes from midnight and daily digests use a UTC hour.
type Settings struct {
	QuietHoursEnabled bool `json:"quiet_hours_enabled"`
	QuietStartMinute  int  `json:"quiet_start_minute"`
	QuietEndMinute    int  `json:"quiet_end_minute"`
	CriticalFallback  bool `json:"critical_fallback"`
	DigestHour        int  `json:"digest_hour"`
}

func DefaultSettings() Settings {
	return Settings{
		QuietHoursEnabled: false,
		QuietStartMinute:  DefaultQuietStartMinute,
		QuietEndMinute:    DefaultQuietEndMinute,
		CriticalFallback:  true,
		DigestHour:        DefaultDigestHour,
	}
}

func (s Settings) Validate() error {
	if s.QuietStartMinute < 0 || s.QuietStartMinute > 1439 || s.QuietEndMinute < 0 || s.QuietEndMinute > 1439 {
		return fmt.Errorf("quiet hours must be between 00:00 and 23:59 UTC")
	}
	if s.QuietStartMinute == s.QuietEndMinute {
		return fmt.Errorf("quiet hours start and end must differ")
	}
	if s.DigestHour < 0 || s.DigestHour > 23 {
		return fmt.Errorf("daily digest hour must be from 0 to 23 UTC")
	}
	return nil
}

// QuietActive reports whether at falls inside the configured quiet hours. The
// start minute is included and the end minute is excluded, so an event exactly
// at quiet end is delivered normally.
func (s Settings) QuietActive(at time.Time) bool {
	if !s.QuietHoursEnabled || s.QuietStartMinute == s.QuietEndMinute {
		return false
	}
	utc := at.UTC()
	minute := utc.Hour()*60 + utc.Minute()
	if s.QuietStartMinute < s.QuietEndMinute {
		return minute >= s.QuietStartMinute && minute < s.QuietEndMinute
	}
	return minute >= s.QuietStartMinute || minute < s.QuietEndMinute
}

// QuietEnd returns the next time quiet hours end at or after at.
func (s Settings) QuietEnd(at time.Time) time.Time {
	utc := at.UTC()
	day := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	end := day.Add(time.Duration(s.QuietEndMinute) * time.Minute)
	if utc.Before(end) {
		return end
	}
	return end.Add(24 * time.Hour)
}

// NextDigestAfter returns the first configured digest hour strictly after at.
func (s Settings) NextDigestAfter(at time.Time) time.Time {
	utc := at.UTC()
	candidate := time.Date(utc.Year(), utc.Month(), utc.Day(), s.DigestHour, 0, 0, 0, time.UTC)
	if !candidate.After(utc) {
		candidate = candidate.Add(24 * time.Hour)
	}
	return candidate
}

// AdjustDueForQuiet moves a non-critical due time out of quiet hours to the end
// of that quiet window. Critical events never move.
func (s Settings) AdjustDueForQuiet(due time.Time, severity Severity) time.Time {
	if severity == Critical || !s.QuietActive(due) {
		return due
	}
	return s.QuietEnd(due)
}
