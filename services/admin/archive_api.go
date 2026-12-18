package admin

import (
	"context"
	"net/http"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/safeguard"
	"github.com/mxpv/podsync/services/update"
)

type MediaArchive interface {
	ArchiveInventory(context.Context, func(int, int)) ([]archive.Object, error)
	ArchiveCleanupPreview(context.Context, string) (update.CleanupPreview, error)
	ArchiveCleanup(context.Context, string, func(update.CleanupPreview) error) (update.CleanupResult, error)
}

// cleanupPlan is a storage cleanup's dry-run plan, sealed for the shared safeguard: running it needs
// the token and the feed ID typed.
type cleanupPlan struct {
	update.CleanupPreview
	safeguard.Seal
}

func sealCleanup(preview update.CleanupPreview) (safeguard.Seal, error) {
	return safeguard.Typed(preview, preview.FeedID)
}

// ArchiveInventory is the last completed checksum scan in this process. A restart loses the cache.
type ArchiveInventory struct {
	Objects       []archive.Object  `json:"objects"`
	Findings      []archive.Finding `json:"findings"`
	FindingCounts map[string]int    `json:"finding_counts"`
	ScannedAt     *time.Time        `json:"scanned_at,omitempty"`
	Bytes         int64             `json:"bytes"`
}

// archiveReporter is implemented by an archive that classifies its inventory into findings.
type archiveReporter interface {
	ArchiveReport(context.Context, func(int, int)) (archive.Report, error)
}

func (s *Server) registerArchiveRoutes(mux *routeMux) {
	mux.HandleFunc("GET /api/v1/media-archive", s.handleArchiveInventory)
	mux.HandleFunc("POST /api/v1/media-archive/scan", s.handleArchiveScan)
	mux.HandleFunc("GET /api/v1/feeds/{id}/archive/cleanup-preview", s.handleArchiveCleanupPreview)
	mux.HandleFunc("POST /api/v1/feeds/{id}/archive/cleanup", s.handleArchiveCleanup)
}

func (s *Server) handleArchiveInventory(w http.ResponseWriter, r *http.Request) {
	s.archiveMu.Lock()
	snapshot := s.archiveSnapshot
	s.archiveMu.Unlock()
	if snapshot.Objects == nil {
		snapshot.Objects = []archive.Object{}
	}
	if snapshot.Findings == nil {
		snapshot.Findings = []archive.Finding{}
	}
	if snapshot.FindingCounts == nil {
		snapshot.FindingCounts = map[string]int{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, snapshot)
}

func (s *Server) handleArchiveScan(w http.ResponseWriter, r *http.Request) {
	op, started := s.ops.Join("media-archive-scan", operation.Spec{Kind: operation.Kind("archive-inventory"), Label: "Scan storage checksums", Owner: UserFromContext(r.Context())})
	if started {
		go func() {
			base := s.opts.WorkContext
			if base == nil {
				base = context.Background()
			}
			ctx, cancel := context.WithTimeout(base, 2*time.Hour)
			defer cancel()
			logTransition(op.ID, s.ops.Running(op.ID))
			progress := func(done, total int) {
				if total > 0 {
					logTransition(op.ID, s.ops.Progress(op.ID, float64(done)/float64(total)))
				}
			}
			var report archive.Report
			var err error
			if reporter, ok := s.opts.Archive.(archiveReporter); ok {
				report, err = reporter.ArchiveReport(ctx, progress)
			} else {
				report.Objects, err = s.opts.Archive.ArchiveInventory(ctx, progress)
			}
			if err != nil {
				log.WithError(err).Error("archive inventory failed")
				logTransition(op.ID, s.ops.Fail(op.ID, "The storage scan failed. The previous inventory is unchanged; check the server log."))
				return
			}
			now := time.Now().UTC()
			if report.Findings == nil {
				report.Findings = []archive.Finding{}
			}
			if report.FindingCounts == nil {
				report.FindingCounts = archive.CountFindings(report.Findings)
			}
			snapshot := ArchiveInventory{Objects: report.Objects, Findings: report.Findings, FindingCounts: report.FindingCounts, ScannedAt: &now}
			for _, item := range report.Objects {
				snapshot.Bytes += item.Size
			}
			s.archiveMu.Lock()
			s.archiveSnapshot = snapshot
			s.archiveMu.Unlock()
			logTransition(op.ID, s.ops.Succeed(op.ID))
		}()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, map[string]string{"operation_id": op.ID})
}

func (s *Server) handleArchiveCleanupPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := s.opts.Archive.ArchiveCleanupPreview(r.Context(), r.PathValue("id"))
	if err != nil {
		writeArchiveError(w, r, err)
		return
	}
	seal, err := sealCleanup(preview)
	if err != nil {
		apierror.Write(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, cleanupPlan{CleanupPreview: preview, Seal: seal})
}

// handleArchiveCleanup deletes the media of the plan's candidates, behind the shared safeguard. The
// plan is recomputed under the feed's lock and must still match the token the client saw.
func (s *Server) handleArchiveCleanup(w http.ResponseWriter, r *http.Request) {
	var req safeguard.Request
	if !decodeBody(w, r, &req) {
		return
	}
	var seal safeguard.Seal
	result, err := s.opts.Archive.ArchiveCleanup(r.Context(), r.PathValue("id"), func(preview update.CleanupPreview) error {
		var err error
		if seal, err = sealCleanup(preview); err != nil {
			return err
		}
		return seal.Check(req)
	})
	if refusal := safeguardRefusal(seal, err); refusal != nil {
		apierror.Write(w, r, refusal)
		return
	}
	if err != nil {
		writeArchiveError(w, r, err)
		return
	}
	log.WithFields(log.Fields{"user": UserFromContext(r.Context()), "feed": r.PathValue("id"), "deleted": result.Deleted}).Warn("admin: storage cleanup confirmed")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, result)
}

func writeArchiveError(w http.ResponseWriter, r *http.Request, err error) {
	var request *update.AudioRequestError
	switch {
	case errors.Is(err, model.ErrNotFound):
		apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: "Feed not found."})
	case errors.As(err, &request):
		apierror.Write(w, r, apierror.Invalid(request.Message, nil))
	default:
		apierror.Write(w, r, err)
	}
}
