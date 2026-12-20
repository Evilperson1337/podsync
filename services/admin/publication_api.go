package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/netpolicy"
	"github.com/mxpv/podsync/pkg/safeguard"
)

type PublicationArchive interface {
	PublicationSnapshots(context.Context, string, string) ([]mgmtstore.PublicationSnapshot, error)
	PublicationSnapshot(context.Context, int64) (mgmtstore.PublicationSnapshot, error)
}
type PublicationRebuilder interface {
	RebuildPublication(context.Context, string) error
}
type PublicationProber interface {
	Probe(context.Context, string) (netpolicy.ProbeResult, error)
}

func (s *Server) registerPublicationRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/publications", s.handlePublications)
	mux.HandleFunc("GET /api/v1/publications/compare", s.handlePublicationComparison)
	mux.HandleFunc("GET /api/v1/publications/{revision}", s.handlePublicationSnapshot)
	if s.opts.PublicationRebuilder != nil {
		mux.HandleFunc("POST /api/v1/feeds/{id}/publications/rebuild", s.handlePublicationRebuild)
	}
	if s.opts.PublicationProber != nil {
		mux.HandleFunc("POST /api/v1/publications/probe", s.handlePublicationProbe)
	}
}

func (s *Server) handlePublications(w http.ResponseWriter, r *http.Request) {
	kind, feedID := r.URL.Query().Get("kind"), r.URL.Query().Get("feed_id")
	if kind == "" {
		kind = "rss"
	}
	if (kind != "rss" && kind != "opml") || (kind == "rss" && feedID == "") || (kind == "opml" && feedID != "") {
		apierror.Write(w, r, apierror.Invalid("Choose a feed RSS or global OPML publication.", nil))
		return
	}
	items, err := s.opts.Publications.PublicationSnapshots(r.Context(), feedID, kind)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	response := map[string]any{"revisions": items}
	if kind == "rss" {
		seal, err := sealRebuild(items)
		if err != nil {
			apierror.Write(w, r, err)
			return
		}
		response["token"] = seal.Token
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, response)
}

// sealRebuild is the plain confirmation of an RSS rebuild: the token covers the feed's retained
// revisions, so a rebuild confirmed against an older list is refused.
func sealRebuild(items []mgmtstore.PublicationSnapshot) (safeguard.Seal, error) {
	type revision struct {
		ID     int64
		SHA256 string
	}
	revisions := make([]revision, 0, len(items))
	for _, item := range items {
		revisions = append(revisions, revision{item.ID, item.SHA256})
	}
	return safeguard.Plain(revisions)
}

func (s *Server) readSnapshot(w http.ResponseWriter, r *http.Request, value string) (mgmtstore.PublicationSnapshot, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 {
		apierror.Write(w, r, apierror.Invalid("Choose a valid revision.", nil))
		return mgmtstore.PublicationSnapshot{}, false
	}
	item, err := s.opts.Publications.PublicationSnapshot(r.Context(), id)
	if errors.Is(err, mgmtstore.ErrPublicationNotFound) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Publication revision not found or expired."})
		return item, false
	}
	if err != nil {
		apierror.Write(w, r, err)
		return item, false
	}
	return item, true
}

func (s *Server) handlePublicationSnapshot(w http.ResponseWriter, r *http.Request) {
	item, ok := s.readSnapshot(w, r, r.PathValue("revision"))
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, item)
}

// changedRegion trims shared leading and trailing lines in linear time. Unchanged lines between
// disjoint edits remain in the region, avoiding a quadratic diff on large feeds.
func changedRegion(before, after string) (string, string) {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	ai, bi := len(a), len(b)
	for ai > start && bi > start && a[ai-1] == b[bi-1] {
		ai--
		bi--
	}
	return strings.Join(a[start:ai], "\n"), strings.Join(b[start:bi], "\n")
}

func (s *Server) handlePublicationComparison(w http.ResponseWriter, r *http.Request) {
	before, ok := s.readSnapshot(w, r, r.URL.Query().Get("before"))
	if !ok {
		return
	}
	after, ok := s.readSnapshot(w, r, r.URL.Query().Get("after"))
	if !ok {
		return
	}
	if before.FeedID != after.FeedID || before.Kind != after.Kind {
		apierror.Write(w, r, apierror.Invalid("Compare two revisions of the same publication.", nil))
		return
	}
	removed, added := changedRegion(before.Content, after.Content)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"before": before, "after": after, "changed": before.SHA256 != after.SHA256, "removed": removed, "added": added})
}

func (s *Server) handlePublicationRebuild(w http.ResponseWriter, r *http.Request) {
	var req safeguard.Request
	if !decodeBody(w, r, &req) {
		return
	}
	items, err := s.opts.Publications.PublicationSnapshots(r.Context(), r.PathValue("id"), "rss")
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	seal, err := sealRebuild(items)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	if !checkSafeguard(w, r, seal, req) {
		return
	}
	err = s.opts.PublicationRebuilder.RebuildPublication(r.Context(), r.PathValue("id"))
	if errors.Is(err, model.ErrNotFound) {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."})
		return
	}
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"rebuilt": true})
}

func (s *Server) handlePublicationProbe(w http.ResponseWriter, r *http.Request) {
	var input struct {
		URL string `json:"url"`
	}
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := s.opts.PublicationProber.Probe(r.Context(), input.URL)
	if errors.Is(err, netpolicy.ErrDenied) {
		apierror.Write(w, r, apierror.Invalid("This probe destination is blocked by the deployment's outbound policy.", map[string]string{"url": "destination not allowed"}))
		return
	}
	if err != nil {
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindUnavailable, Message: "The allowed destination could not be reached."})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, result)
}
