// Package cookiefile reads Netscape-format cookie files (the format curl and yt-dlp use, and that
// browser "cookies.txt" export extensions produce) and turns them into an http.CookieJar.
//
// Cookie values are credentials. Nothing in this package logs them, and errors identify a bad
// entry by line number only, never by its content.
package cookiefile

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// httpOnlyPrefix marks an HttpOnly cookie in curl's extension of the Netscape format; without it
// such lines would be mistaken for comments and silently dropped.
const httpOnlyPrefix = "#HttpOnly_"

// Entry is one cookie from a Netscape cookie file.
type Entry struct {
	// Domain is the cookie domain as written, possibly with a leading dot.
	Domain string
	// IncludeSubdomains is the file's second column: whether subdomains of Domain also match.
	IncludeSubdomains bool
	Path              string
	Secure            bool
	HTTPOnly          bool
	// Expires is zero for a session cookie.
	Expires time.Time
	Name    string
	Value   string
}

// host returns Domain without its leading dot.
func (e Entry) host() string {
	return strings.TrimPrefix(strings.ToLower(e.Domain), ".")
}

// Parse reads Netscape cookie file entries from r. Blank lines and comments are skipped.
func Parse(r io.Reader) ([]Entry, error) {
	var entries []Entry
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimRight(scanner.Text(), "\r")
		httpOnly := false
		if strings.HasPrefix(text, httpOnlyPrefix) {
			httpOnly = true
			text = strings.TrimPrefix(text, httpOnlyPrefix)
		} else if strings.HasPrefix(text, "#") {
			continue
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		fields := strings.Split(text, "\t")
		if len(fields) != 7 {
			return nil, fmt.Errorf("line %d: expected 7 tab-separated fields, found %d", line, len(fields))
		}
		expires, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("line %d: invalid expiry", line)
		}
		entry := Entry{
			Domain:            fields[0],
			IncludeSubdomains: strings.EqualFold(fields[1], "TRUE"),
			Path:              fields[2],
			Secure:            strings.EqualFold(fields[3], "TRUE"),
			HTTPOnly:          httpOnly,
			Name:              fields[5],
			Value:             fields[6],
		}
		if expires > 0 {
			entry.Expires = time.Unix(expires, 0).UTC()
		}
		if entry.Domain == "" || entry.Name == "" {
			return nil, fmt.Errorf("line %d: missing domain or name", line)
		}
		entries = append(entries, entry)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read cookie file: %w", err)
	}
	return entries, nil
}

// LoadFile parses the Netscape cookie file at path.
func LoadFile(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Select returns the entries that belong to one of domains (the domain itself or a subdomain of
// it) and have not expired at now, plus how many matching entries were dropped as expired.
// Browser exports usually contain cookies for every site the user visited; selecting keeps those
// from ever being sent to, or written out for, the provider.
func Select(entries []Entry, now time.Time, domains ...string) (selected []Entry, expired int) {
	for _, entry := range entries {
		if !matchesDomain(entry.host(), domains) {
			continue
		}
		if !entry.Expires.IsZero() && !entry.Expires.After(now) {
			expired++
			continue
		}
		selected = append(selected, entry)
	}
	return selected, expired
}

func matchesDomain(host string, domains []string) bool {
	for _, domain := range domains {
		domain = strings.TrimPrefix(strings.ToLower(domain), ".")
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// NewJar returns a cookie jar holding entries, so requests get cookies by the normal domain, path,
// Secure and expiry rules rather than a hand-built Cookie header.
func NewJar(entries []Entry) (http.CookieJar, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		scheme := "http"
		if entry.Secure {
			scheme = "https"
		}
		path := entry.Path
		if path == "" {
			path = "/"
		}
		cookie := &http.Cookie{
			Name:     entry.Name,
			Value:    entry.Value,
			Path:     path,
			Secure:   entry.Secure,
			HttpOnly: entry.HTTPOnly,
			Expires:  entry.Expires,
		}
		// A Domain attribute makes the cookie apply to subdomains; leaving it empty keeps the
		// cookie host-only, matching the file's include-subdomains column.
		if entry.IncludeSubdomains {
			cookie.Domain = entry.host()
		}
		jar.SetCookies(&url.URL{Scheme: scheme, Host: entry.host(), Path: path}, []*http.Cookie{cookie})
	}
	return jar, nil
}
