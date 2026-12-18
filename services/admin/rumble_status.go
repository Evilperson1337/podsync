package admin

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/mxpv/podsync/internal/cookiefile"
)

// RumbleSession is the running Rumble session configuration plus what updates have learned about
// it; see Runtime.RumbleSession.
type RumbleSession struct {
	// CookiesFile is providers.rumble.cookies_file, "" when no session is configured.
	CookiesFile string
	// LastCheck is nil until a Rumble update has used the configured session.
	LastCheck *RumbleSessionCheck
}

// RumbleSessionCheck records whether Rumble reported Premium access on an update that used the
// session. It is the only evidence the session works: Rumble serves an expired session ordinary
// signed-out pages rather than an error.
type RumbleSessionCheck struct {
	CheckedAt     time.Time
	FeedID        string
	PremiumAccess bool
}

// Rumble session states, from best to worst. The dashboard styles them; Message explains them.
const (
	RumbleSessionEntitled  = "entitled"   // the last update saw Premium access
	RumbleSessionUnchecked = "unchecked"  // the file looks usable; no update has tried it yet
	RumbleSessionNone      = "none"       // no session configured, but Rumble feeds exist
	RumbleSessionNoPremium = "no_premium" // the last update saw no Premium access
	RumbleSessionExpired   = "expired"    // every rumble.com cookie in the file has expired
	RumbleSessionError     = "error"      // the file cannot be read or parsed
)

// RumbleSessionStatus is the dashboard's view of the Rumble session. It never includes cookie
// values.
type RumbleSessionStatus struct {
	State       string `json:"state"`
	Message     string `json:"message"`
	CookiesFile string `json:"cookies_file,omitempty"`
	// Cookies counts unexpired rumble.com cookies; ExpiredCookies the expired ones.
	Cookies        int `json:"cookies"`
	ExpiredCookies int `json:"expired_cookies"`
	// EarliestExpiry is the soonest expiry among the session's persistent cookies.
	EarliestExpiry      *time.Time `json:"earliest_expiry,omitempty"`
	InsecurePermissions bool       `json:"insecure_permissions,omitempty"`
	LastCheckAt         *time.Time `json:"last_check_at,omitempty"`
	LastCheckFeed       string     `json:"last_check_feed,omitempty"`
}

// buildRumbleSessionStatus inspects the configured cookie file and combines it with the last
// check. It returns nil when there is neither a session nor a Rumble feed to report on.
func buildRumbleSessionStatus(session RumbleSession, hasRumbleFeeds bool, now time.Time) *RumbleSessionStatus {
	path := strings.TrimSpace(session.CookiesFile)
	if path == "" {
		if !hasRumbleFeeds {
			return nil
		}
		return &RumbleSessionStatus{
			State:   RumbleSessionNone,
			Message: "No Rumble session is configured, so Premium episodes are skipped. Set providers.rumble.cookies_file to download the ones your account is entitled to.",
		}
	}

	status := &RumbleSessionStatus{CookiesFile: path}
	info, err := os.Stat(path)
	if err != nil {
		status.State, status.Message = RumbleSessionError, fmt.Sprintf("Cannot read the cookies file: %v", err)
		return status
	}
	status.InsecurePermissions = runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0
	entries, err := cookiefile.LoadFile(path)
	if err != nil {
		status.State, status.Message = RumbleSessionError, fmt.Sprintf("The cookies file is not a Netscape cookies.txt file (%v). Re-export it in Netscape format.", err)
		return status
	}
	selected, expired := cookiefile.Select(entries, now, "rumble.com")
	status.Cookies, status.ExpiredCookies = len(selected), expired
	status.EarliestExpiry = earliestSessionExpiry(selected)
	if len(selected) == 0 {
		status.State, status.Message = RumbleSessionExpired, "Every rumble.com cookie in the file has expired. Export a fresh cookies.txt from a signed-in browser."
		return status
	}

	check := session.LastCheck
	switch {
	case check == nil:
		status.State, status.Message = RumbleSessionUnchecked, "Not checked yet. The next update of a Rumble feed confirms whether Rumble accepts the session."
	case info.ModTime().After(check.CheckedAt):
		status.State, status.Message = RumbleSessionUnchecked, "The cookies file changed after the last check. The next update of a Rumble feed confirms the new session."
	case check.PremiumAccess:
		status.State, status.Message = RumbleSessionEntitled, "Rumble reports Premium access, so Premium episodes are downloaded."
	default:
		status.State, status.Message = RumbleSessionNoPremium, "Rumble reported no Premium access on the last update: the session has probably expired, or the account has no Premium. Premium episodes are skipped until you export a fresh cookies.txt."
	}
	if check != nil {
		checkedAt := check.CheckedAt
		status.LastCheckAt, status.LastCheckFeed = &checkedAt, check.FeedID
	}
	return status
}

// earliestSessionExpiry ignores Cloudflare's own cookies (__cf_bm, cf_clearance, ...): they last
// minutes, are re-issued automatically, and are not part of the account session, so they would
// make every session look about to expire.
func earliestSessionExpiry(entries []cookiefile.Entry) *time.Time {
	var earliest *time.Time
	for _, entry := range entries {
		if entry.Expires.IsZero() || strings.HasPrefix(entry.Name, "__cf") || strings.HasPrefix(entry.Name, "cf_") {
			continue
		}
		if earliest == nil || entry.Expires.Before(*earliest) {
			expires := entry.Expires
			earliest = &expires
		}
	}
	return earliest
}
