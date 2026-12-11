// Package admin serves the Podsync admin interface: a separate, authenticated listener with a
// dashboard and JSON API, kept apart from the public podcast server so a reverse proxy can
// protect it without affecting feed and episode URLs.
package admin

import (
	"embed"
	"encoding/json"
	"expvar"
	"fmt"
	"io/fs"
	"net/http"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/internal/logbuf"
	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/oidcauth"
	"github.com/mxpv/podsync/pkg/session"
	"github.com/mxpv/podsync/services/webui"
)

//go:embed ui
var uiFiles embed.FS

// Options configures the admin server.
type Options struct {
	Config     Config
	Runtime    Runtime
	DB         db.Storage
	Version    string
	ConfigPath string
	// Schema is the JSON Schema of the configuration, served at /api/schema and used to mask
	// secrets.
	Schema *configschema.Schema
	// Store enables the configuration editor; without it the interface is read-only.
	Store ConfigStore
	// Files enables directory and signature file helpers in the editor.
	Files Files
	// Setup marks a first-run configuration so the UI can guide the user through initial setup.
	Setup bool
	// Signatures enables checking episodes for signature clips and applying signature rules.
	Signatures SignatureJobs
	// Logs enables the Logs page: recent log entries and processing reports.
	Logs *logbuf.Buffer
	// Sessions and Users enable signing in with a local account. A valid admin session is accepted
	// alongside the configured Basic or proxy authentication.
	Sessions *session.Manager
	Users    UserDirectory
	// OIDC, with Sessions and Users, enables sign-in through an identity provider. Groups decides
	// who is an administrator.
	OIDC   *oidcauth.Client
	Groups authz.GroupMapping
	// DebugEndpoints serves runtime metrics at /debug/vars, behind the admin check like every route.
	DebugEndpoints bool
}

// Server is the admin HTTP server.
type Server struct {
	http.Server
	opts    Options
	auth    *authenticator
	static  http.Handler // the embedded UI files
	routes  []string     // every pattern the admin router serves, each behind authorize
	skip    SkipPreviews
	learner ClipLearner
	audio   AudioPreviews
}

// New creates the admin server. Config must already be validated.
func New(opts Options) (*Server, error) {
	auth, err := newAuthenticator(opts.Config)
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		return nil, errors.Wrap(err, "failed to load admin UI")
	}

	if opts.Sessions != nil && opts.Users != nil {
		auth.sessions = opts.Sessions
	}
	srv := &Server{opts: opts, auth: auth}
	mux := &routeMux{ServeMux: http.NewServeMux()}
	mux.HandleFunc("GET /api/me", srv.handleMe)
	mux.HandleFunc("GET /api/status", srv.handleStatus)
	mux.HandleFunc("GET /api/schema", srv.handleSchema)
	mux.HandleFunc("GET /api/feed-url", srv.handleCheckFeedURL)
	mux.HandleFunc("POST /api/feeds/{id}/update", srv.handleUpdateNow)
	mux.HandleFunc("GET /api/feeds/{id}/episodes", srv.handleEpisodes)
	if opts.Signatures != nil {
		srv.registerSignatureRoutes(mux)
		if skip, ok := opts.Signatures.(SkipPreviews); ok {
			srv.skip = skip
			srv.registerSkipRoutes(mux)
		}
		if audio, ok := opts.Signatures.(AudioPreviews); ok {
			srv.audio = audio
			srv.registerAudioRoutes(mux)
		}
		if learner, ok := opts.Signatures.(ClipLearner); ok {
			srv.learner = learner
			srv.registerLearnRoutes(mux)
		}
	}
	if opts.Store != nil {
		srv.registerConfigRoutes(mux)
	}
	if opts.Files != nil {
		srv.registerFileRoutes(mux)
	}
	if opts.Logs != nil {
		srv.registerLogRoutes(mux)
	}
	if srv.sessionsEnabled() {
		srv.registerUserRoutes(mux)
	}
	if opts.DebugEndpoints {
		mux.Handle("GET /debug/vars", expvar.Handler())
	}
	// The new interface, previewed beside the old one until it replaces it workspace by workspace.
	mux.Handle("GET "+webui.Prefix, webui.Handler())
	mux.Handle("GET /", http.FileServerFS(static))

	bind := opts.Config.BindAddress
	if bind == "*" {
		bind = ""
	}
	srv.Addr = fmt.Sprintf("%s:%d", bind, opts.Config.Port)
	srv.routes = mux.patterns
	protected := auth.wrap(requireSameOrigin(authorize(authz.ActionAdminister, mux)))
	if !srv.sessionsEnabled() {
		srv.Handler = securityHeaders(apierror.Middleware(protected))
		return srv, nil
	}
	srv.static = http.FileServerFS(static)
	signIn := srv.sessionRoutes()
	srv.Handler = securityHeaders(apierror.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if srv.isPublic(r.URL.Path) {
			signIn.ServeHTTP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	})))
	return srv, nil
}

type meResponse struct {
	User     string `json:"user"`
	AuthMode string `json:"auth_mode"`
	Version  string `json:"version"`
	Editable bool   `json:"editable"`
	Setup    bool   `json:"setup"`
	// Signatures reports that the signature tools (and clip uploads they rely on) are available.
	Signatures bool `json:"signatures"`
	// Files reports that file uploads (clips, cookies) are available.
	Files bool `json:"files"`
	// Logs reports that the Logs page is available.
	Logs bool `json:"logs"`
	// SessionLogin reports that local accounts can sign in at /api/v1/session.
	SessionLogin bool `json:"session_login"`
	// Role is the signed-in user's role, which decides the navigation the new interface shows.
	Role authz.Role `json:"role"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, meResponse{User: UserFromContext(r.Context()), AuthMode: s.opts.Config.Auth, Version: s.opts.Version, Editable: s.opts.Store != nil, Setup: s.opts.Setup, Signatures: s.opts.Signatures != nil && s.opts.Files != nil, Files: s.opts.Files != nil, Logs: s.opts.Logs != nil, SessionLogin: s.sessionsEnabled(), Role: PrincipalFromContext(r.Context()).Role})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	status := buildStatus(r.Context(), s.opts.DB, s.opts.Runtime)
	status.Version = s.opts.Version
	status.ConfigPath = s.opts.ConfigPath
	writeJSON(w, status)
}

func (s *Server) handleUpdateNow(w http.ResponseWriter, r *http.Request) {
	feedID := r.PathValue("id")
	queued, err := s.opts.Runtime.UpdateNow(feedID)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrFeedNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err, nil, nil)
		return
	}
	log.WithFields(log.Fields{"feed_id": feedID, "user": UserFromContext(r.Context()), "queued": queued}).Info("feed update requested via the admin interface")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]bool{"queued": queued})
}

func (s *Server) handleSchema(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.opts.Schema)
}

func writeJSON(w http.ResponseWriter, value interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.WithError(err).Warn("admin: failed to write response")
	}
}

// routeMux records every pattern it serves, so a test can check each route is authorized.
type routeMux struct {
	*http.ServeMux
	patterns []string
}

func (m *routeMux) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.HandleFunc(pattern, handler)
}

func (m *routeMux) Handle(pattern string, handler http.Handler) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, handler)
}
