package web

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
	"unicode"

	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/model"
)

// FeedLifecycleReader reports which feeds are unpublished or being deleted, so the public server
// refuses their RSS, OPML entries and enclosures without revealing their stored bytes.
type FeedLifecycleReader interface {
	UnpublishedFeedIDs(context.Context) (map[string]bool, error)
}

// Server is Podsync's public web server: an http.Server pre-configured with handlers for feed/
// episode file serving and /health. Create one with New. Its reads are public by design.
type Server struct {
	http.Server
	db        db.Storage
	feedCount func() int
	lifecycle FeedLifecycleReader
}

// SetFeedCount reports the number of configured feeds in /health. The function is called on
// every request, so it reflects configuration reloads.
func (s *Server) SetFeedCount(count func() int) {
	s.feedCount = count
}

// SetLifecycleReader makes the public server enforce feed unpublished state.
func (s *Server) SetLifecycleReader(reader FeedLifecycleReader) {
	s.lifecycle = reader
}

// Config holds the [server] TOML settings that configure New.
type Config struct {
	// Hostname to use for download links
	Hostname string `toml:"hostname" doc:"Public base URL used in feed and episode links, e.g. \"https://podcasts.example.com\". Defaults to http://localhost:<port>."`
	// Port is a server port to listen to
	Port int `toml:"port" doc:"Port of the podcast web server (default 8080)."`
	// Bind a specific IP addresses for server
	// "*": bind all IP addresses which is default option
	// localhost or 127.0.0.1  bind a single IPv4 address
	BindAddress string `toml:"bind_address" doc:"Address to listen on. Empty or \"*\" listens on all addresses."`
	// Flag indicating if the server will use TLS
	TLS bool `toml:"tls" doc:"Serve HTTPS directly. Requires certificate_path and key_file_path; not needed behind a TLS reverse proxy."`
	// Path to a certificate file for TLS connections
	CertificatePath string `toml:"certificate_path" doc:"TLS certificate file, used when tls is enabled."`
	// Path to a private key file for TLS connections
	KeyFilePath string `toml:"key_file_path" doc:"TLS private key file, used when tls is enabled."`
	// Specify path for reverse proxy and only [A-Za-z0-9]
	Path string `toml:"path" doc:"Optional URL path prefix for feeds and episodes (letters and digits only), for reverse proxies that route by path."`
	// DataDir is a path to a directory to keep XML feeds and downloaded episodes,
	// that will be available to user via web server for download.
	DataDir string `toml:"data_dir" doc:"Deprecated: use storage.local.data_dir."`
	// WebUIEnabled is a flag indicating if web UI is enabled
	WebUIEnabled bool `toml:"web_ui" doc:"Serve the simple public feed list at /index.html (feeds must have opml enabled)."`
	// DebugEndpoints enables runtime metrics at /debug/vars. They are served by the admin interface,
	// behind admin sign-in, never by this public server.
	DebugEndpoints bool `toml:"debug_endpoints" doc:"Expose runtime metrics at /debug/vars on the admin interface, behind admin sign-in. Needs [admin] enabled."`
}

// New builds a Server serving storage (feed XML and episode media) under cfg.Path, plus /health. It configures srv.Addr and srv.Handler but does not start listening; call
// ListenAndServe (or ListenAndServeTLS, if cfg.TLS is set) to do that. The returned Server's
// feedCount is nil until SetFeedCount is called, in which case /health omits the configured_feeds
// field (see healthCheckHandler).
func New(cfg Config, storage http.FileSystem, database db.Storage) *Server {
	port := cfg.Port
	if port == 0 {
		port = 8080
	}

	bindAddress := cfg.BindAddress
	if bindAddress == "*" {
		bindAddress = ""
	}

	srv := Server{
		db: database,
	}

	srv.Addr = fmt.Sprintf("%s:%d", bindAddress, port)
	log.Debugf("using address: %s:%s", bindAddress, srv.Addr)

	// Use a custom mux instead of http.DefaultServeMux to avoid exposing
	// debug endpoints registered by imported packages (security fix for #799)
	mux := http.NewServeMux()

	fileServer := srv.gateUnpublished(serveStorage(storage), storage, cfg.Path)

	log.Debugf("handle path: /%s", cfg.Path)
	mux.Handle(fmt.Sprintf("/%s", cfg.Path), fileServer)

	// The legacy public listing page is served from local storage's embedded web UI when
	// server.web_ui is enabled. It is registered explicitly so the public file server can keep
	// refusing directories, listings and storage-root index files.
	if cfg.WebUIEnabled {
		webUI := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			file, err := storage.Open("/index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer func() { _ = file.Close() }()
			info, err := file.Stat()
			if err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			data, err := io.ReadAll(file)
			if err != nil {
				http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if r.Method == http.MethodHead {
				w.Header().Set("Content-Length", fmt.Sprint(len(data)))
				return
			}
			_, _ = w.Write(data)
		})
		mux.Handle("GET /{$}", webUI)
		mux.Handle("GET /index.html", webUI)
	}

	// Add health check endpoint
	mux.HandleFunc("/health", srv.healthCheckHandler)

	// Runtime metrics (/debug/vars) are diagnostics, not public reads, so they live on the admin
	// interface behind admin sign-in. See docs/wayfinder/tickets/0013-phase-3-access-control.md.

	srv.Handler = guardPublicPaths(mux)

	return &srv
}

// HealthStatus is the JSON body returned by GET /health. Status is "healthy" or "unhealthy"; the
// endpoint responds with HTTP 503 when unhealthy or when computing the status itself failed.
type HealthStatus struct {
	Status            string         `json:"status"`
	Timestamp         time.Time      `json:"timestamp"`
	FailedEpisodes    int            `json:"failed_episodes,omitempty"`
	FailureCategories map[string]int `json:"failure_categories,omitempty"`
	Message           string         `json:"message,omitempty"`
	ConfiguredFeeds   *int           `json:"configured_feeds,omitempty"`
}

func (s *Server) healthCheckHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	status, err := s.healthStatus(r)
	if s.feedCount != nil {
		count := s.feedCount()
		status.ConfiguredFeeds = &count
		// Having no feeds is a setup state, not a failure: keep the status healthy so container
		// health checks pass while the user edits the configuration.
		if count == 0 && err == nil && status.Status == "healthy" {
			status.Message = "no feeds configured; add [feeds.<id>] sections to the configuration file"
		}
	}

	if err != nil {
		log.WithError(err).Error("health check database error")
		status.Status = "unhealthy"
		status.Message = "database error during health check"
		w.WriteHeader(http.StatusServiceUnavailable)
	} else if status.Status == "unhealthy" {
		w.WriteHeader(http.StatusServiceUnavailable)
	} else {
		w.WriteHeader(http.StatusOK)
	}

	json.NewEncoder(w).Encode(status)
}

func (s *Server) healthStatus(r *http.Request) (HealthStatus, error) {
	ctx := r.Context()
	if summary, err := s.db.GetHealthSummary(ctx); err == nil && time.Since(summary.ComputedAt) < 5*time.Second {
		log.WithFields(log.Fields{"computed_at": summary.ComputedAt, "failed_episodes": summary.FailedEpisodes}).Debug("using persisted health summary cache")
		return HealthStatus{
			Status:            summary.Status,
			Timestamp:         time.Now(),
			FailedEpisodes:    summary.FailedEpisodes,
			FailureCategories: summary.FailureCategories,
			Message:           summary.Message,
		}, nil
	}

	failedCount := 0
	failureCategories := map[string]int{}
	cutoffTime := time.Now().Add(-24 * time.Hour)
	err := s.db.WalkFeeds(ctx, func(feed *model.Feed) error {
		return s.db.WalkEpisodes(ctx, feed.ID, func(episode *model.Episode) error {
			if episode.Status == model.EpisodeError && !episode.LastErrorAt.IsZero() && episode.LastErrorAt.After(cutoffTime) {
				failedCount++
				category := episode.FailureCategory
				if category == "" {
					category = model.FailureCategoryUnknown
				}
				failureCategories[category]++
			}
			return nil
		})
	})
	if err != nil {
		return HealthStatus{Timestamp: time.Now()}, err
	}

	status := HealthStatus{Timestamp: time.Now()}
	if failedCount > 0 {
		status.Status = "unhealthy"
		status.FailedEpisodes = failedCount
		status.FailureCategories = failureCategories
		status.Message = fmt.Sprintf("found %d failed downloads in the last 24 hours", failedCount)
	} else {
		status.Status = "healthy"
		status.Message = "no recent download failures detected"
	}
	log.WithFields(log.Fields{"status": status.Status, "failed_episodes": status.FailedEpisodes, "failure_categories": status.FailureCategories}).Info("refreshing persisted health summary")
	// Persisting the summary is a cache to avoid recomputing on every request; a write failure
	// doesn't invalidate the status just computed above.
	if err := s.db.SetHealthSummary(ctx, &model.HealthSummary{
		Status:            status.Status,
		Timestamp:         status.Timestamp,
		FailedEpisodes:    status.FailedEpisodes,
		FailureCategories: status.FailureCategories,
		Message:           status.Message,
		ComputedAt:        time.Now(),
	}); err != nil {
		log.WithError(err).Warn("failed to persist health summary cache")
	}
	return status, nil
}

// redirector is storage that sends some downloads elsewhere. S3 storage in "podsync" mode
// redirects episodes to short-lived signed bucket URLs, so the bucket can stay private.
type redirector interface {
	RedirectURL(name string) (string, bool, error)
}

// guardPublicPaths rejects unsafe request paths before routing, so backslashes, control
// characters and dot segments never reach the public file server or its lifecycle gate.
func guardPublicPaths(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unsafePublicPath(r.URL) {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func unsafePublicPath(u *url.URL) bool {
	requestPath := u.Path
	if requestPath == "" || !strings.HasPrefix(requestPath, "/") {
		return true
	}
	if strings.ContainsRune(requestPath, '\\') || hasControlRune(requestPath) {
		return true
	}
	escaped := strings.ToLower(u.EscapedPath())
	if strings.Contains(escaped, "%5c") || strings.Contains(escaped, "%00") {
		return true
	}
	trimmed := strings.TrimPrefix(requestPath, "/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" {
		return false
	}
	for _, segment := range strings.Split(trimmed, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

// publicStorageName maps a request path under the configured base to its validated storage object
// name. It rejects backslashes, control characters, dot segments, empty segments and directory
// style paths instead of cleaning them, so gating and file serving see the same name.
func publicStorageName(requestPath, base string) (string, bool) {
	if requestPath == "" || !strings.HasPrefix(requestPath, "/") {
		return "", false
	}
	if strings.ContainsRune(requestPath, '\\') || hasControlRune(requestPath) {
		return "", false
	}
	trimmed := strings.TrimPrefix(requestPath, "/")
	base = strings.Trim(base, "/")
	if base != "" {
		switch {
		case trimmed == base:
			trimmed = ""
		case strings.HasPrefix(trimmed, base+"/"):
			trimmed = trimmed[len(base)+1:]
		default:
			return "", false
		}
	}
	if trimmed == "" {
		return "", true
	}
	if strings.HasSuffix(trimmed, "/") {
		return "", false
	}
	parts := strings.Split(trimmed, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
	}
	return strings.Join(parts, "/"), true
}

// isStagedStorageName reports whether name is a temporary publish or partial file that must never
// be served publicly.
func isStagedStorageName(name string) bool {
	for _, segment := range strings.Split(name, "/") {
		lower := strings.ToLower(segment)
		if strings.Contains(lower, ".tmp-") || strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ".part") {
			return true
		}
	}
	return false
}

func unpublishedName(name string, unpublished map[string]bool) bool {
	for id := range unpublished {
		if strings.EqualFold(name, id) || strings.EqualFold(name, id+".xml") ||
			strings.HasPrefix(strings.ToLower(name), strings.ToLower(id)+"/") {
			return true
		}
	}
	return false
}

// gateUnpublished refuses an unpublished feed's RSS, directories, enclosures and staged files with
// a plain 404 before any redirect, and filters the feed out of a served OPML document. Names are
// normalized once before both the gate and the file server or redirector see them.
func (s *Server) gateUnpublished(next http.Handler, storage http.FileSystem, base string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := publicStorageName(r.URL.Path, base)
		if !ok || name == "" || isStagedStorageName(name) {
			http.NotFound(w, r)
			return
		}
		if s.lifecycle != nil {
			unpublished, err := s.lifecycle.UnpublishedFeedIDs(r.Context())
			if err != nil {
				log.WithError(err).Error("could not read feed unpublished state")
				http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
				return
			}
			if len(unpublished) > 0 {
				if unpublishedName(name, unpublished) {
					http.NotFound(w, r)
					return
				}
				if strings.EqualFold(name, "podsync.opml") {
					if s.serveFilteredOPML(w, r, storage, name, unpublished) {
						return
					}
				}
			}
		}
		normalized := r.Clone(r.Context())
		u := *r.URL
		u.Path = "/" + name
		u.RawPath = ""
		normalized.URL = &u
		next.ServeHTTP(w, normalized)
	})
}

// serveFilteredOPML writes the stored OPML with unpublished outlines removed. It reports false
// when the OPML cannot be opened so the normal file server handles missing files.
func (s *Server) serveFilteredOPML(w http.ResponseWriter, r *http.Request, storage http.FileSystem, name string, unpublished map[string]bool) bool {
	file, err := storage.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(file)
	if err != nil {
		log.WithError(err).Error("could not read OPML")
		http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
		return true
	}
	filtered, err := filterOPML(data, func(xmlURL string) bool {
		parsed, err := url.Parse(xmlURL)
		if err != nil {
			return false
		}
		path := parsed.Path
		for id := range unpublished {
			if strings.EqualFold(path, id+".xml") || strings.HasSuffix(strings.ToLower(path), "/"+strings.ToLower(id)+".xml") {
				return true
			}
		}
		return false
	})
	if err != nil {
		log.WithError(err).Error("could not filter OPML")
		http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
		return true
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	if r.Method != http.MethodHead {
		_, _ = w.Write(filtered)
	}
	return true
}

// filterOPML copies the XML token stream, skipping outlined feeds exclude matches by xmlUrl.
func filterOPML(data []byte, exclude func(xmlURL string) bool) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	encoder := xml.NewEncoder(&out)
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if start, ok := token.(xml.StartElement); ok && strings.EqualFold(start.Name.Local, "outline") {
			xmlURL := ""
			for _, attr := range start.Attr {
				if strings.EqualFold(attr.Name.Local, "xmlurl") {
					xmlURL = attr.Value
					break
				}
			}
			if xmlURL != "" && exclude(xmlURL) {
				if err := decoder.Skip(); err != nil {
					return nil, err
				}
				continue
			}
		}
		if err := encoder.EncodeToken(token); err != nil {
			return nil, err
		}
	}
	if err := encoder.Flush(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// publicFileSystem adapts the public URL namespace to storage object names: it validates the
// name, never exposes directories or staged temporary files, and passes only a relative storage
// name to the backend.
type publicFileSystem struct {
	storage http.FileSystem
}

func (p publicFileSystem) Open(name string) (http.File, error) {
	object, ok := publicStorageName(name, "")
	if !ok || object == "" || isStagedStorageName(object) {
		return nil, os.ErrNotExist
	}
	file, err := p.storage.Open(object)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if info.IsDir() {
		_ = file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}

// serveStorage serves files from storage, redirecting the ones storage says to redirect. Reads are
// public by design (docs/wayfinder/tickets/0013-phase-3-access-control.md), so no credentials are
// checked here. A redirect is never cached, because the signed URL it points to expires.
func serveStorage(storage http.FileSystem) http.Handler {
	files := http.FileServer(publicFileSystem{storage: storage})
	r, ok := storage.(redirector)
	if !ok {
		return files
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet || req.Method == http.MethodHead {
			if object, valid := publicStorageName(req.URL.Path, ""); valid && object != "" && !isStagedStorageName(object) {
				target, redirect, err := r.RedirectURL(path.Clean(req.URL.Path))
				if err != nil {
					log.WithError(err).WithField("path", req.URL.Path).Error("could not sign a download URL")
					http.Error(w, "storage unavailable", http.StatusBadGateway)
					return
				}
				if redirect {
					w.Header().Set("Cache-Control", "no-store")
					http.Redirect(w, req, target, http.StatusFound)
					return
				}
			}
		}
		files.ServeHTTP(w, req)
	})
}
