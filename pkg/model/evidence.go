package model

import "github.com/mxpv/podsync/pkg/redact"

// Evidence is the redacted historical record of one download or hook run, stored beside the
// execution history and exposed through the episode Decision Trace. It captures what actually
// ran, not what the feed configuration says later.
type Evidence struct {
	Kind            string            `json:"kind"`    // "download" or "hook"
	Outcome         string            `json:"outcome"` // "succeeded" or "failed"
	Error           string            `json:"error,omitempty"`
	FailureCategory string            `json:"failure_category,omitempty"`
	ReasonCode      string            `json:"reason_code,omitempty"`
	Download        *DownloadEvidence `json:"download,omitempty"`
	Hook            *HookEvidence     `json:"hook,omitempty"`
}

// DownloadEvidence is the downloader dependency, actual arguments and effective feed settings
// snapshot for one download attempt.
type DownloadEvidence struct {
	Downloader DownloaderEvidence `json:"downloader"`
	Args       []string           `json:"args"`
	Settings   DownloadSettings   `json:"settings"`
}

// DownloaderEvidence identifies the downloader binary and its support tools.
type DownloaderEvidence struct {
	Binary         string   `json:"binary,omitempty"`
	Version        string   `json:"version,omitempty"`
	Dependencies   []string `json:"dependencies,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

// DownloadSettings is the effective feed configuration at the moment of a download.
type DownloadSettings struct {
	FeedID        string                `json:"feed_id"`
	Provider      string                `json:"provider,omitempty"`
	SourceURL     string                `json:"source_url"`
	MediaURL      string                `json:"media_url,omitempty"`
	Format        string                `json:"format"`
	Quality       string                `json:"quality"`
	MaxHeight     int                   `json:"max_height,omitempty"`
	CustomFormat  *CustomFormatSnapshot `json:"custom_format,omitempty"`
	YouTubeDLArgs []string              `json:"youtube_dl_args,omitempty"`
	Filters       FilterSnapshot        `json:"filters"`
	PageSize      int                   `json:"page_size,omitempty"`
	PlaylistSort  string                `json:"playlist_sort,omitempty"`
}

// CustomFormatSnapshot is the custom_format setting captured for a download.
type CustomFormatSnapshot struct {
	YouTubeDLFormat string `json:"youtube_dl_format"`
	Extension       string `json:"extension"`
}

// FilterSnapshot is the feed's effective filters captured for a download.
type FilterSnapshot struct {
	Title          string `json:"title,omitempty"`
	NotTitle       string `json:"not_title,omitempty"`
	Description    string `json:"description,omitempty"`
	NotDescription string `json:"not_description,omitempty"`
	MinDuration    int64  `json:"min_duration,omitempty"`
	MaxDuration    int64  `json:"max_duration,omitempty"`
	MaxAge         int    `json:"max_age,omitempty"`
	MinAge         int    `json:"min_age,omitempty"`
}

// HookEvidence records one configured hook run: which hook, how it ran, and its sanitized
// outcome. Commands and environment values are not stored.
type HookEvidence struct {
	List            string `json:"list"`
	Index           int    `json:"index"`
	Name            string `json:"name,omitempty"`
	Mode            string `json:"mode"`
	Shell           string `json:"shell,omitempty"`
	TimeoutSeconds  int    `json:"timeout_seconds"`
	Outcome         string `json:"outcome"`
	Error           string `json:"error,omitempty"`
	FailureCategory string `json:"failure_category,omitempty"`
	ReasonCode      string `json:"reason_code,omitempty"`
}

// SanitizeEvidence redacts secrets from every text field and argument before storage or display.
func SanitizeEvidence(evidence Evidence) Evidence {
	evidence.Error = redact.Text(evidence.Error)
	if evidence.Download != nil {
		download := SanitizeDownloadEvidence(*evidence.Download)
		evidence.Download = &download
	}
	if evidence.Hook != nil {
		hook := *evidence.Hook
		hook.Name = redact.Text(hook.Name)
		hook.Shell = redact.Text(hook.Shell)
		hook.Error = redact.Text(hook.Error)
		evidence.Hook = &hook
	}
	return evidence
}

// SanitizeDownloadEvidence redacts secrets from downloader, arguments and settings snapshot.
func SanitizeDownloadEvidence(evidence DownloadEvidence) DownloadEvidence {
	evidence.Downloader.Binary = redact.Text(evidence.Downloader.Binary)
	evidence.Downloader.Version = redact.Text(evidence.Downloader.Version)
	deps := make([]string, len(evidence.Downloader.Dependencies))
	for i, dep := range evidence.Downloader.Dependencies {
		deps[i] = redact.Text(dep)
	}
	evidence.Downloader.Dependencies = deps
	evidence.Args = redact.Arguments(evidence.Args)

	settings := &evidence.Settings
	settings.SourceURL = redact.Text(settings.SourceURL)
	settings.MediaURL = redact.Text(settings.MediaURL)
	settings.Provider = redact.Text(settings.Provider)
	settings.YouTubeDLArgs = redact.Arguments(settings.YouTubeDLArgs)
	settings.Filters = FilterSnapshot{
		Title:          redact.Text(settings.Filters.Title),
		NotTitle:       redact.Text(settings.Filters.NotTitle),
		Description:    redact.Text(settings.Filters.Description),
		NotDescription: redact.Text(settings.Filters.NotDescription),
		MinDuration:    settings.Filters.MinDuration,
		MaxDuration:    settings.Filters.MaxDuration,
		MaxAge:         settings.Filters.MaxAge,
		MinAge:         settings.Filters.MinAge,
	}
	if settings.CustomFormat != nil {
		settings.CustomFormat.YouTubeDLFormat = redact.Text(settings.CustomFormat.YouTubeDLFormat)
		settings.CustomFormat.Extension = redact.Text(settings.CustomFormat.Extension)
	}
	return evidence
}
