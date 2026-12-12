package model

import (
	"time"
)

// Default configuration values applied when a feed or the top-level config leaves the
// corresponding field unset, plus PathRegex, the allowed character set for a feed's URL path.
const (
	DefaultFormat        = FormatVideo
	DefaultQuality       = QualityHigh
	DefaultPageSize      = 50
	DefaultUpdatePeriod  = 6 * time.Hour
	DefaultLogMaxSize    = 50 // megabytes
	DefaultLogMaxAge     = 30 // days
	DefaultLogMaxBackups = 7
	PathRegex            = `^[A-Za-z0-9]+$`
)
