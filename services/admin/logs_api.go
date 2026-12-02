package admin

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mxpv/podsync/internal/logbuf"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
)

func (s *Server) registerLogRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/logs/download", s.handleLogsDownload)
	mux.HandleFunc("GET /api/reports", s.handleReports)
}

func logQuery(r *http.Request) logbuf.Query {
	values := r.URL.Query()
	q := logbuf.Query{Level: values.Get("level"), Text: strings.TrimSpace(values.Get("q"))}
	if feedID := values.Get("feed"); feedID != "" {
		q.Field = map[string]string{"feed_id": feedID}
	}
	q.Since, _ = strconv.ParseUint(values.Get("since"), 10, 64)
	q.Before, _ = strconv.ParseUint(values.Get("before"), 10, 64)
	q.Limit, _ = strconv.Atoi(values.Get("limit"))
	return q
}

// handleLogs returns recent log entries, filtered. With since it returns only newer entries, which
// is how the page follows the log.
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.opts.Logs.Query(logQuery(r)))
}

// handleLogsDownload sends the matching entries as plain text, one line each.
func (s *Server) handleLogsDownload(w http.ResponseWriter, r *http.Request) {
	q := logQuery(r)
	q.Limit = 2000
	result := s.opts.Logs.Query(q)
	var b strings.Builder
	for _, e := range result.Entries {
		fmt.Fprintf(&b, "%s %-7s %s", e.Time.Format(time.RFC3339), strings.ToUpper(e.Level), e.Message)
		keys := make([]string, 0, len(e.Fields))
		for key := range e.Fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			fmt.Fprintf(&b, " %s=%q", key, e.Fields[key])
		}
		b.WriteByte('\n')
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="podsync.log"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(b.String()))
}

// ProcessingReport is what happened to one episode the last time its media was processed.
type ProcessingReport struct {
	FeedID    string    `json:"feed_id"`
	FeedTitle string    `json:"feed_title,omitempty"`
	EpisodeID string    `json:"episode_id"`
	Title     string    `json:"title"`
	File      string    `json:"file"`
	At        time.Time `json:"at"`
	// Outcome is "cut" when the media was trimmed, "none" when nothing needed cutting and "problem"
	// when a skip source could not be used.
	Outcome         string              `json:"outcome"`
	OriginalSeconds float64             `json:"original_seconds"`
	FinalSeconds    float64             `json:"final_seconds"`
	Lines           []update.ReportLine `json:"lines"`
}

const (
	defaultReports = 100
	maxReports     = 500
)

// handleReports lists the latest processing reports, newest first, built from the trim record kept on
// each episode. Filters: feed, outcome (cut, none, problem) and q (text in the title, file or lines).
func (s *Server) handleReports(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	limit, _ := strconv.Atoi(values.Get("limit"))
	if limit <= 0 {
		limit = defaultReports
	}
	if limit > maxReports {
		limit = maxReports
	}
	wantFeed, wantOutcome, needle := values.Get("feed"), values.Get("outcome"), strings.ToLower(strings.TrimSpace(values.Get("q")))

	var reports []ProcessingReport
	for _, runtimeFeed := range s.opts.Runtime.Feeds() {
		feedConfig := runtimeFeed.Config
		if wantFeed != "" && feedConfig.ID != wantFeed {
			continue
		}
		err := s.opts.DB.WalkEpisodes(r.Context(), feedConfig.ID, func(episode *model.Episode) error {
			if episode.Trim == nil {
				return nil
			}
			report := buildProcessingReport(feedConfig, episode)
			if wantOutcome != "" && report.Outcome != wantOutcome {
				return nil
			}
			if needle != "" && !reportMatches(report, needle) {
				return nil
			}
			reports = append(reports, report)
			return nil
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err, nil, nil)
			return
		}
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].At.After(reports[j].At) })
	total := len(reports)
	if len(reports) > limit {
		reports = reports[:limit]
	}
	if reports == nil {
		reports = []ProcessingReport{}
	}
	writeJSON(w, map[string]interface{}{"reports": reports, "total": total})
}

func buildProcessingReport(feedConfig *feed.Config, episode *model.Episode) ProcessingReport {
	record := episode.Trim
	file := feed.EpisodeName(feedConfig, episode)
	report := ProcessingReport{
		FeedID: feedConfig.ID, EpisodeID: episode.ID, Title: episode.Title, File: file, At: record.At,
		Outcome: "none", OriginalSeconds: record.OriginalSeconds, FinalSeconds: record.FinalSeconds,
		Lines: update.TrimReport(file, episode.ID, record),
	}
	if record.Applied {
		report.Outcome = "cut"
	}
	for _, source := range record.Sources {
		if source.State != "ok" {
			report.Outcome = "problem"
		}
	}
	return report
}

func reportMatches(report ProcessingReport, needle string) bool {
	if strings.Contains(strings.ToLower(report.Title), needle) || strings.Contains(strings.ToLower(report.File), needle) || strings.Contains(strings.ToLower(report.FeedID), needle) {
		return true
	}
	for _, line := range report.Lines {
		if strings.Contains(strings.ToLower(line.Text), needle) {
			return true
		}
	}
	return false
}
