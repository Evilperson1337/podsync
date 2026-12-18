package main

import "strings"

// settingTier names the one owner of a configuration setting. The decisions are in
// docs/wayfinder/tickets/0008-configuration-ownership.md.
type settingTier string

const (
	// tierDeployment settings come from the file or environment and are read-only in the admin UI.
	tierDeployment settingTier = "deployment"
	// tierSecret settings are references to a credential (an environment variable or a file).
	// Their values are never shown or exported.
	tierSecret settingTier = "secret"
	// tierManagement settings are stored in the management store and editable in the admin UI.
	tierManagement settingTier = "management"
)

// settingTiers assigns each configuration path to its owner. A path belongs to the longest prefix
// listed here, so "admin" is deployment-owned except "admin.password_hash", which is a secret.
var settingTiers = map[string]settingTier{
	"server":                        tierDeployment,
	"recovery":                      tierDeployment,
	"outbound":                      tierDeployment,
	"storage":                       tierDeployment,
	"database":                      tierDeployment,
	"log":                           tierDeployment,
	"admin":                         tierDeployment,
	"admin.password_hash":           tierSecret,
	"signatures":                    tierDeployment,
	"audiobookshelf":                tierDeployment,
	"hooks":                         tierDeployment,
	"access":                        tierDeployment,
	"oidc":                          tierDeployment,
	"oidc.client_secret":            tierSecret,
	"downloader":                    tierDeployment,
	"downloader.self_update":        tierManagement,
	"downloader.timeout":            tierManagement,
	"cleanup":                       tierManagement,
	"tokens":                        tierSecret,
	"providers.rumble.cookies_file": tierSecret,
	"feeds":                         tierManagement,
}

// tierOf returns the owner of a dotted configuration path, such as "feeds.news.url".
// ok is false when no prefix matches, which the coverage test reports as a missing assignment.
func tierOf(path string) (tier settingTier, ok bool) {
	parts := strings.Split(path, ".")
	for n := len(parts); n > 0; n-- {
		if tier, ok := settingTiers[strings.Join(parts[:n], ".")]; ok {
			return tier, true
		}
	}
	return "", false
}
