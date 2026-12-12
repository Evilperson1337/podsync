package main

import "fmt"

// noFeedsWarning returns the startup warning for an installation with no feeds, or "" when feeds
// are configured. Starting with no feeds is supported: the warning says where to add them.
func noFeedsWarning(cfg *Config, configPath string) string {
	if len(cfg.Feeds) > 0 {
		return ""
	}
	if cfg.Admin.Enabled {
		return fmt.Sprintf("No feeds are configured yet. Add them in the admin interface at %s.", adminURL(cfg.Admin))
	}
	return fmt.Sprintf("No feeds are configured in %s. Add [feeds.<id>] sections to it (changes are picked up automatically), or enable the admin interface with [admin] enabled = true to configure Podsync from a browser; see docs/admin.md.", absPath(configPath))
}
