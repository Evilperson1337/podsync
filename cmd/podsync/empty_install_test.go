package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
)

const emptyInstallConfig = "[server]\nport = 8080\n"

func TestNoFeedsWarning(t *testing.T) {
	withFeeds := &Config{Feeds: map[string]*feed.Config{"show": {ID: "show"}}}
	assert.Empty(t, noFeedsWarning(withFeeds, "config.toml"), "no warning when feeds are configured")

	withAdmin := &Config{}
	withAdmin.Admin.Enabled = true
	withAdmin.Admin.ApplyDefaults()
	warning := noFeedsWarning(withAdmin, "config.toml")
	assert.Contains(t, warning, "admin interface at "+adminURL(withAdmin.Admin), "with the admin interface on, point to it")

	warning = noFeedsWarning(&Config{}, "config.toml")
	assert.Contains(t, warning, absPath("config.toml"), "without the admin interface, point to the file")
	assert.Contains(t, warning, "[admin] enabled = true")
	assert.Contains(t, warning, "docs/admin.md")
}

// An installation with no feeds starts, schedules nothing, and the admin runtime reports no feeds.
func TestEmptyInstallStarts(t *testing.T) {
	reloader, updater, queue, _ := newTestReloader(t, emptyInstallConfig)
	runtime := adminRuntime{reloader: reloader, schedule: reloader.schedule}

	assert.Equal(t, 0, reloader.FeedCount())
	assert.Empty(t, runtime.Feeds())
	assert.Empty(t, updater.feeds)
	assert.Empty(t, queue.enqueued, "nothing runs when there are no feeds")
	assert.NotEmpty(t, noFeedsWarning(reloader.Current(), "config.toml"))
}

// An installation that starts empty picks up a feed added later, and schedules it.
func TestEmptyInstallSchedulesFeedAddedLater(t *testing.T) {
	reloader, updater, _, path := newTestReloader(t, emptyInstallConfig)
	require.NoError(t, os.WriteFile(path, []byte(emptyInstallConfig+`
[feeds.show]
url = "https://www.youtube.com/channel/SYNTHETIC"
update_period = "6h"
`), 0o644))

	changes, err := reloader.Reload("test")
	require.NoError(t, err)
	assert.Equal(t, []string{"show"}, changes.Added)
	assert.Equal(t, 1, reloader.FeedCount())
	assert.Contains(t, updater.feeds, "show")

	scheduled, ok := reloader.schedule.Lookup("show")
	require.True(t, ok, "the new feed is on the schedule")
	assert.Equal(t, "@every 6h0m0s", scheduled.Spec)
}
