// Package admin serves the Podsync admin interface: a separate, authenticated listener with a
// dashboard and JSON API, kept apart from the public podcast server so a reverse proxy can
// protect it without affecting feed and episode URLs.
package admin

import (
	"context"
	"embed"
	"encoding/json"
	"expvar"
	"fmt"
	"io/fs"
	"net/http"
	"sync"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/internal/logbuf"
	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/oidcauth"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/session"
	"github.com/mxpv/podsync/services/update"
	"github.com/mxpv/podsync/services/webui"
)

//go:embed ui
var uiFiles embed.FS

// Options configures the admin server.
type Options struct {
	Recovery   RecoveryVault
	Signals    Signals
	Webhooks   Webhooks
	Retirement Retirement
	// Deletion enables permanent deletion of retired feeds.
	Deletion FeedDeletion
	// StoreReplacing reports whether a restore has the management store closed. While it does,
	// every request is answered 503 with the maintenance flag. Nil means never.
	StoreReplacing func() bool
	// RestoreActive reports whether a restore or rehearsal holds the runtime restore gate. While
	// it does, reads and operation polling stay available but state-changing requests are refused
	// so nothing interleaves with the restore window. Nil means never.
	RestoreActive        func() bool
	Engine               EngineRoom // enables the Engine Room routes: downloader versions, pin and rollback
	Archive              MediaArchive
	WorkContext          context.Context
	Publications         PublicationArchive
	PublicationRebuilder PublicationRebuilder
	PublicationProber    PublicationProber
	// Ledger inventories episodes and applies their administrator choices.
	Ledger     EpisodeLedger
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
	// Operations is the registry the server reports operations from, shared with the schedule so
	// scheduled updates show up too. Nil gives the server a registry of its own.
	Operations *operation.Registry
	// Reviews enables per-field RSS metadata decisions.
	Reviews          MetadataReviews
	HistoryRetention HistoryRetention
	// History enables the Decision Trace for an episode.
	History           EpisodeHistory
	MetadataPublisher interface {
		RepublishMetadata(context.Context, string) error
	}
	// Profiles, with Store, enables audio profiles that are copied into feeds.
	Profiles AudioProfiles
}

// Server is the admin HTTP server.
type Server struct {
	http.Server
	opts            Options
	archiveMu       sync.Mutex
	archiveSnapshot ArchiveInventory
	auth            *authenticator
	static          http.Handler // the embedded UI files
	routes          []string     // every pattern the admin router serves, each behind authorize
	skip            SkipPreviews
	learner         ClipLearner
	audio           AudioPreviews
	// ops holds the operations this server's 202 responses and the schedule started. In memory: a
	// restart forgets them.
	ops *operation.Registry
	// artwork keeps the feed artwork the Library shows, fetched from its source.
	artwork *artworkCache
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
	ops := opts.Operations
	if ops == nil {
		ops = operation.NewRegistry(nil)
	}
	srv := &Server{opts: opts, auth: auth, ops: ops, artwork: newArtworkCache(nil)}
	mux := &routeMux{ServeMux: http.NewServeMux()}
	srv.registerRecoveryRoutes(mux)
	if opts.Signals != nil {
		srv.registerSignalRoutes(mux)
	}
	if opts.Webhooks != nil {
		srv.registerWebhookRoutes(mux)
	}
	if opts.Retirement != nil {
		srv.registerRetirementRoutes(mux)
	}
	if opts.Deletion != nil {
		srv.registerDeletionRoutes(mux)
	}
	mux.HandleFunc("GET /api/me", srv.handleMe)
	mux.HandleFunc("GET /api/status", srv.handleStatus)
	mux.HandleFunc("GET /api/schema", srv.handleSchema)
	mux.HandleFunc("GET /api/feed-url", srv.handleCheckFeedURL)
	mux.HandleFunc("POST /api/feeds/{id}/update", srv.handleUpdateNow)
	mux.HandleFunc("GET /api/feeds/{id}/episodes", srv.handleEpisodes)
	mux.HandleFunc("GET /api/v1/feeds/{id}/episodes/{episode}", srv.handleEpisode)
	mux.HandleFunc("GET /api/v1/library", srv.handleLibrary)
	if opts.Archive != nil {
		srv.registerArchiveRoutes(mux)
	}
	if opts.Publications != nil {
		srv.registerPublicationRoutes(mux)
	}
	if opts.Ledger != nil {
		srv.registerLedgerRoutes(mux)
	}
	mux.HandleFunc("GET /api/v1/feeds/{id}/artwork", srv.handleArtwork)
	if opts.Reviews != nil {
		srv.registerMetadataReviewRoutes(mux)
	}
	if opts.HistoryRetention != nil {
		srv.registerHistoryRoutes(mux)
	}
	if opts.History != nil {
		mux.HandleFunc("GET /api/v1/feeds/{id}/episodes/{episode}/trace", srv.handleEpisodeTrace)
	}
	mux.HandleFunc("GET /api/v1/operations", operation.ListHandler(srv.ops, PrincipalFromContext))
	mux.HandleFunc("GET /api/v1/operations/{id}", operation.GetHandler(srv.ops, PrincipalFromContext))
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
		if opts.Profiles != nil {
			srv.registerProfileRoutes(mux)
		}
	}
	if opts.Files != nil {
		srv.registerFileRoutes(mux)
	}
	if opts.Logs != nil {
		srv.registerLogRoutes(mux)
	}
	if opts.Engine != nil {
		srv.registerEngineRoutes(mux)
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
		srv.Handler = securityHeaders(apierror.Middleware(srv.closedForRestore(srv.pausedForRestore(protected))))
		return srv, nil
	}
	srv.static = http.FileServerFS(static)
	signIn := srv.sessionRoutes()
	srv.Handler = securityHeaders(apierror.Middleware(srv.closedForRestore(srv.pausedForRestore(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if srv.isPublic(r.URL.Path) {
			signIn.ServeHTTP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	})))))
	return srv, nil
}

// pausedForRestore keeps reads and operation polling available while a restore or rehearsal holds
// the runtime gate, but refuses state-changing requests so none interleaves with the restore.
func (s *Server) pausedForRestore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.opts.RestoreActive != nil && s.opts.RestoreActive() {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
			default:
				w.Header().Set("Retry-After", "5")
				apierror.Write(w, r, apierror.Conflict("A restore is in progress. Changes are paused until it finishes. Nothing was changed.", ""))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// closedForRestore answers 503 with the maintenance flag while a restore has the management store
// closed or its restored settings failed to reload. Sessions, users and settings live there, so
// nothing, sign-in included, can be served safely until it reopens or the process restarts.
func (s *Server) closedForRestore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.opts.StoreReplacing != nil && s.opts.StoreReplacing() {
			w.Header().Set("Retry-After", "5")
			apierror.Write(w, r, apierror.Maintenance("A restore is replacing the management database or needs a restart. Check the server log if this persists."))
			return
		}
		next.ServeHTTP(w, r)
	})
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
	// AuthMethod is how this request was signed in: password or oidc (a session), basic, or proxy.
	// It is empty for a session stored before sessions recorded a method.
	AuthMethod authz.Method `json:"auth_method"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	principal := PrincipalFromContext(r.Context())
	writeJSON(w, meResponse{User: UserFromContext(r.Context()), AuthMode: s.opts.Config.Auth, Version: s.opts.Version, Editable: s.opts.Store != nil, Setup: s.opts.Setup, Signatures: s.opts.Signatures != nil && s.opts.Files != nil, Files: s.opts.Files != nil, Logs: s.opts.Logs != nil, SessionLogin: s.sessionsEnabled(), Role: principal.Role, AuthMethod: principal.Method})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	status := buildStatus(r.Context(), s.opts.DB, s.opts.Runtime)
	status.Version = s.opts.Version
	status.ConfigPath = s.opts.ConfigPath
	writeJSON(w, status)
}

// updateNowResponse is the 202 body of POST /api/feeds/{id}/update. Queued is false when an
// update of the feed was already queued or running; OperationID then names the operation that
// follows that update.
type updateNowResponse struct {
	Queued      bool   `json:"queued"`
	OperationID string `json:"operation_id"`
}

func (s *Server) handleUpdateNow(w http.ResponseWriter, r *http.Request) {
	feedID := r.PathValue("id")
	user := UserFromContext(r.Context())
	if !s.feedConfigured(feedID) {
		writeError(w, http.StatusNotFound, errors.Wrapf(ErrFeedNotFound, "%q", feedID), nil, nil)
		return
	}
	op, queued, err := FollowFeedUpdate(s.ops, feedID, user, func(watch update.RunWatcher) (bool, error) {
		return s.opts.Runtime.UpdateNow(feedID, watch)
	})
	if err != nil {
		if errors.Is(err, ErrFeedRetired) {
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindConflict, Message: "This feed's updates are stopped or retired. Resume or restore it before updating."})
			return
		}
		if errors.Is(err, ErrRestoreInProgress) {
			apierror.Write(w, r, apierror.Conflict("A restore is in progress. Feed updates are paused until it finishes. Nothing was changed.", ""))
			return
		}
		status := http.StatusInternalServerError
		if errors.Is(err, ErrFeedNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err, nil, nil)
		return
	}
	log.WithFields(log.Fields{"feed_id": feedID, "user": user, "queued": queued, "operation_id": op.ID}).Info("feed update requested via the admin interface")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(updateNowResponse{Queued: queued, OperationID: op.ID})
}

// logTransition records a refused operation move. The registry refuses only moves the table does
// not allow, which a producer should never ask for.
func logTransition(id string, err error) {
	if err != nil {
		log.WithError(err).WithField("operation_id", id).Warn("admin: operation state not updated")
	}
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
