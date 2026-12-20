package model

import "testing"

func TestIsEpisodePublishable(t *testing.T) {
	tests := []struct {
		status EpisodeStatus
		want   bool
	}{
		{EpisodeNew, false},
		{EpisodePlanned, false},
		{EpisodeDownloading, false},
		{EpisodeProcessing, false},
		{EpisodeStored, true},
		{EpisodePublished, true},
		{EpisodeDownloaded, true},
		{EpisodeError, false},
		{EpisodeCleaned, false},
		{EpisodeStatus("unknown"), false},
		{EpisodeStatus(""), false},
	}
	for _, tt := range tests {
		t.Run(string(tt.status), func(t *testing.T) {
			if got := IsEpisodePublishable(tt.status); got != tt.want {
				t.Errorf("IsEpisodePublishable(%q) = %v, want %v", tt.status, got, tt.want)
			}
		})
	}
}
