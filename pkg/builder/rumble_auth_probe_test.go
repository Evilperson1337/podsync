package builder

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/internal/cookiefile"
)

// rumbleProbeMarkers are strings whose presence differs between anonymous and signed-in pages in
// many sites' markup. Comparing their counts helps find a reliable "signed in" marker (needed to
// detect a silently expired session) and how Premium/subscriber items are labelled.
var rumbleProbeMarkers = []string{
	"logout", "log out", "sign out", "signout", "sign in", "signin", "login",
	"premium", "rumble premium", "locked", "subscribers only", "subscriber", "members only", "join",
}

type rumbleProbePage struct {
	url      string
	items    []*rumbleItem
	gridOnly int
	nextURL  string
	markers  map[string]int
}

type rumbleProbeRun struct {
	pages       []rumbleProbePage
	cookieNames []string
}

// TestRumbleAuthProbe is a manual investigation tool, not a regression test: it scrapes a live
// Rumble channel anonymously and with a cookie file, using the production fetch and parse code,
// and logs how the results differ. It is skipped unless configured through the environment:
//
//	PODSYNC_RUMBLE_PROBE_URL      channel URL, e.g. https://rumble.com/c/Example (required)
//	PODSYNC_RUMBLE_PROBE_COOKIES  Netscape cookie file for an entitled account (required)
//	PODSYNC_RUMBLE_PROBE_PAGES    listing pages to fetch per run (default 1)
//	PODSYNC_RUMBLE_PROBE_OUT      directory to save the fetched HTML for manual comparison
//
// Run with: go test ./pkg/builder -run TestRumbleAuthProbe -v -count=1
//
// Cookie values are never logged. Saved HTML is account-specific; keep it out of the repository.
func TestRumbleAuthProbe(t *testing.T) {
	rawURL := os.Getenv("PODSYNC_RUMBLE_PROBE_URL")
	cookiePath := os.Getenv("PODSYNC_RUMBLE_PROBE_COOKIES")
	if rawURL == "" || cookiePath == "" {
		t.Skip("set PODSYNC_RUMBLE_PROBE_URL and PODSYNC_RUMBLE_PROBE_COOKIES to run the Rumble auth probe")
	}
	pages := 1
	if raw := os.Getenv("PODSYNC_RUMBLE_PROBE_PAGES"); raw != "" {
		n, err := strconv.Atoi(raw)
		require.NoError(t, err, "PODSYNC_RUMBLE_PROBE_PAGES")
		pages = n
	}
	outDir := os.Getenv("PODSYNC_RUMBLE_PROBE_OUT")
	if outDir != "" {
		require.NoError(t, os.MkdirAll(outDir, 0o700))
	}

	info, err := ParseURL(rawURL)
	require.NoError(t, err)
	startURL, _ := rumbleChannelURL(info.ItemID, info.LinkType)

	entries, err := cookiefile.LoadFile(cookiePath)
	require.NoError(t, err)
	selected, expired := cookiefile.Select(entries, time.Now(), "rumble.com")
	t.Logf("cookie file: %d entries, %d apply to rumble.com, %d rumble.com entries already expired", len(entries), len(selected), expired)
	for _, entry := range selected {
		expiry := "session"
		if !entry.Expires.IsZero() {
			expiry = entry.Expires.Format(time.RFC3339)
		}
		t.Logf("  cookie %q domain=%s path=%s secure=%v httponly=%v expires=%s", entry.Name, entry.Domain, entry.Path, entry.Secure, entry.HTTPOnly, expiry)
	}
	require.NotEmpty(t, selected, "no unexpired rumble.com cookies in the cookie file")

	logger := log.New()
	logger.SetLevel(log.WarnLevel)

	probe := func(mode string, authenticated bool) rumbleProbeRun {
		b, err := NewRumbleBuilder("")
		require.NoError(t, err)
		if authenticated {
			jar, err := cookiefile.NewJar(selected)
			require.NoError(t, err)
			b.client.Jar = jar
		}
		var run rumbleProbeRun
		current := startURL
		for page := 1; page <= pages && current != ""; page++ {
			html, err := b.fetchHTML(t.Context(), current)
			require.NoError(t, err, "%s page %d", mode, page)
			if outDir != "" {
				path := filepath.Join(outDir, fmt.Sprintf("%s-page%d.html", mode, page))
				require.NoError(t, os.WriteFile(path, []byte(html), 0o600))
			}
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
			require.NoError(t, err)
			items, nextURL, err := b.parseListing(doc, current, info.LinkType, logger)
			require.NoError(t, err)
			grid := parseRumbleGridItems(doc, current, info.LinkType, logger)

			lower := strings.ToLower(html)
			markers := map[string]int{}
			for _, marker := range rumbleProbeMarkers {
				markers[marker] = strings.Count(lower, marker)
			}
			run.pages = append(run.pages, rumbleProbePage{url: current, items: items, gridOnly: len(grid), nextURL: nextURL, markers: markers})
			current = nextURL
		}
		if authenticated {
			u, _ := url.Parse(startURL)
			for _, cookie := range b.client.Jar.Cookies(u) {
				run.cookieNames = append(run.cookieNames, cookie.Name)
			}
			sort.Strings(run.cookieNames)
		}
		return run
	}

	anonymous := probe("anonymous", false)
	authenticated := probe("authenticated", true)

	guids := func(run rumbleProbeRun) (map[string]*rumbleItem, []string) {
		byID := map[string]*rumbleItem{}
		var order []string
		for _, page := range run.pages {
			for _, item := range page.items {
				if _, ok := byID[item.episode.ID]; !ok {
					order = append(order, item.episode.ID)
				}
				byID[item.episode.ID] = item
			}
		}
		return byID, order
	}
	anonByID, anonOrder := guids(anonymous)
	authByID, authOrder := guids(authenticated)

	for _, run := range []struct {
		mode string
		run  rumbleProbeRun
	}{{"anonymous", anonymous}, {"authenticated", authenticated}} {
		for i, page := range run.run.pages {
			t.Logf("%s page %d: %d items via parser, %d items in embedded grid JSON, next page: %v (%s)", run.mode, i+1, len(page.items), page.gridOnly, page.nextURL != "", page.url)
		}
	}

	t.Logf("anonymous: %d episodes, authenticated: %d episodes", len(anonOrder), len(authOrder))
	for _, id := range authOrder {
		if _, ok := anonByID[id]; !ok {
			item := authByID[id]
			t.Logf("  ONLY WITH AUTH: %s %q status=%s url=%s", id, item.episode.Title, item.status, item.episode.VideoURL)
		}
	}
	for _, id := range anonOrder {
		if _, ok := authByID[id]; !ok {
			t.Logf("  ONLY ANONYMOUS: %s %q", id, anonByID[id].episode.Title)
		}
	}

	if len(anonymous.pages) > 0 && len(authenticated.pages) > 0 {
		t.Log("marker counts on page 1 (anonymous -> authenticated):")
		for _, marker := range rumbleProbeMarkers {
			a, b := anonymous.pages[0].markers[marker], authenticated.pages[0].markers[marker]
			flag := ""
			if a != b {
				flag = "  <- differs"
			}
			t.Logf("  %-18q %4d -> %4d%s", marker, a, b, flag)
		}
	}

	original := make([]string, 0, len(selected))
	for _, entry := range selected {
		original = append(original, entry.Name)
	}
	t.Logf("cookie names sent: %v", original)
	t.Logf("cookie names in jar after the run (new names mean Rumble set or rotated cookies): %v", authenticated.cookieNames)
}
