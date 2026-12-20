package builder

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

func readCurrentGridFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "rumble", "current_grid.html"))
	require.NoError(t, err)
	return string(data)
}

// TestParseRumbleListingPrefersGrid is a regression test for current Rumble markup, where the first
// listing page server-renders only a "featured" card: the HTML selectors used to match that single
// card and never read the grid JSON holding the full list.
func TestParseRumbleListingPrefersGrid(t *testing.T) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(readCurrentGridFixture(t)))
	require.NoError(t, err)

	items, next, err := (&RumbleBuilder{}).parseListing(doc, "https://rumble.com/c/Example", model.TypeChannel, log.New())
	require.NoError(t, err)
	require.Len(t, items, 3)
	require.Equal(t, []string{"v1aaaa", "v2bbbb", "v3cccc"}, []string{items[0].episode.ID, items[1].episode.ID, items[2].episode.ID})
	require.Equal(t, model.AccessPublic, items[0].episode.AccessLevel)
	require.Equal(t, model.AccessPremium, items[1].episode.AccessLevel)
	require.Equal(t, model.AccessLevel(""), items[2].episode.AccessLevel, "an unrecognized tier stays unknown")
	require.True(t, items[1].viewerPremium)
	require.Equal(t, "https://rumble.com/c/Example?page=2", next)
}

type fixtureTransport struct{ body string }

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(f.body)), Header: http.Header{}, Request: req}, nil
}

// TestRumbleBuildReportsViewerPremiumAccess checks the per-viewer has_access_to_premium flag reaches
// model.Feed, which the updater uses to decide whether Premium episodes may be downloaded.
func TestRumbleBuildReportsViewerPremiumAccess(t *testing.T) {
	for _, entitled := range []bool{true, false} {
		body := readCurrentGridFixture(t)
		if !entitled {
			body = strings.ReplaceAll(body, `"has_access_to_premium":true`, `"has_access_to_premium":false`)
		}
		b, err := NewRumbleBuilder("")
		require.NoError(t, err)
		b.client.Transport = fixtureTransport{body: body}

		result, err := b.Build(t.Context(), &feed.Config{URL: "https://rumble.com/c/Example", PageSize: 3})
		require.NoError(t, err)
		require.Len(t, result.Episodes, 3)
		require.Equal(t, entitled, result.ViewerPremiumAccess)
	}
}

type recordingTransport struct {
	body    string
	cookies []string
}

func (r *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	for _, cookie := range req.Cookies() {
		r.cookies = append(r.cookies, cookie.Name)
	}
	return fixtureTransport{body: r.body}.RoundTrip(req)
}

// TestRumbleBuilderSendsSessionCookies checks a configured session reaches Rumble's listing
// requests (only its rumble.com cookies), and that an unusable cookie file degrades to anonymous
// scraping instead of failing the feed.
func TestRumbleBuilderSendsSessionCookies(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.txt")
	require.NoError(t, os.WriteFile(valid, []byte("# Netscape HTTP Cookie File\n"+
		".rumble.com\tTRUE\t/\tTRUE\t4102444800\tu_s\tsession\n"+
		".example.org\tTRUE\t/\tTRUE\t4102444800\tunrelated\tx\n"), 0o600))
	broken := filepath.Join(dir, "broken.txt")
	require.NoError(t, os.WriteFile(broken, []byte("not a cookie file"), 0o600))

	tests := []struct {
		name        string
		cookiesFile string
		wantCookies []string
	}{
		{"session", valid, []string{"u_s"}},
		{"unusable file", broken, nil},
		{"missing file", filepath.Join(dir, "missing.txt"), nil},
		{"none configured", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := NewRumbleBuilder(tt.cookiesFile)
			require.NoError(t, err)
			transport := &recordingTransport{body: readCurrentGridFixture(t)}
			b.client.Transport = transport

			result, err := b.Build(t.Context(), &feed.Config{URL: "https://rumble.com/c/Example", PageSize: 3})
			require.NoError(t, err)
			require.Equal(t, tt.wantCookies, transport.cookies)
			require.Equal(t, tt.wantCookies != nil, result.SessionAttached)
		})
	}
}
