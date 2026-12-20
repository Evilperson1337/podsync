package admin

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/services/update"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeArchive plans to clean every name in candidates; cleanup empties it, as a real one would.
type fakeArchive struct {
	mu         sync.Mutex
	candidates []string
	findings   []archive.Finding
	cleanups   int
}

func (*fakeArchive) ArchiveInventory(context.Context, func(int, int)) ([]archive.Object, error) {
	return []archive.Object{{Object: fs.Object{Name: "show/ep.mp3", Size: 5}, SHA256: "checksum"}}, nil
}

func (f *fakeArchive) ArchiveReport(ctx context.Context, progress func(int, int)) (archive.Report, error) {
	objects, err := f.ArchiveInventory(ctx, progress)
	if err != nil {
		return archive.Report{}, err
	}
	f.mu.Lock()
	findings := append([]archive.Finding(nil), f.findings...)
	f.mu.Unlock()
	if findings == nil {
		findings = []archive.Finding{}
	}
	return archive.Report{Objects: objects, Findings: findings, FindingCounts: archive.CountFindings(findings)}, nil
}
func (f *fakeArchive) ArchiveCleanupPreview(_ context.Context, id string) (update.CleanupPreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.previewLocked(id)
}
func (f *fakeArchive) previewLocked(id string) (update.CleanupPreview, error) {
	if id == "missing" {
		return update.CleanupPreview{}, model.ErrNotFound
	}
	plan := update.CleanupPreview{FeedID: id, Candidates: []update.CleanupObject{}, Warning: "Dry run"}
	for _, name := range f.candidates {
		plan.Candidates = append(plan.Candidates, update.CleanupObject{EpisodeID: name, Name: id + "/" + name + ".mp3", Size: 5})
		plan.Bytes += 5
	}
	return plan, nil
}
func (f *fakeArchive) ArchiveCleanup(_ context.Context, id string, accept func(update.CleanupPreview) error) (update.CleanupResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	plan, err := f.previewLocked(id)
	if err != nil {
		return update.CleanupResult{}, err
	}
	if err := accept(plan); err != nil {
		return update.CleanupResult{}, err
	}
	f.cleanups++
	f.candidates = nil
	return update.CleanupResult{Deleted: len(plan.Candidates), Bytes: plan.Bytes}, nil
}
func (f *fakeArchive) ran() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cleanups
}

func TestArchiveScanPublishesCompletedInventoryAsOperation(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	scan := serve(srv, requestFor("POST /api/v1/media-archive/scan", cookie))
	require.Equal(t, http.StatusAccepted, scan.Code, scan.Body.String())
	assert.Contains(t, scan.Body.String(), "operation_id")
	require.Eventually(t, func() bool {
		srv.archiveMu.Lock()
		defer srv.archiveMu.Unlock()
		return srv.archiveSnapshot.ScannedAt != nil
	}, time.Second, time.Millisecond)
	inventory := serve(srv, requestFor("GET /api/v1/media-archive", cookie))
	require.Equal(t, http.StatusOK, inventory.Code)
	assert.Contains(t, inventory.Body.String(), "checksum")
	preview := serve(srv, requestFor("GET /api/v1/feeds/show/archive/cleanup-preview", cookie))
	require.Equal(t, http.StatusOK, preview.Code)
}

func TestArchiveScanPublishesFindingsSeparatelyFromObjects(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	fake := srv.opts.Archive.(*fakeArchive)
	fake.mu.Lock()
	fake.findings = []archive.Finding{{Kind: archive.FindingStaged, Name: "show/ep.mp3.tmp-1", FeedID: "show", Reason: "Temporary staged object"}}
	fake.mu.Unlock()
	scan := serve(srv, requestFor("POST /api/v1/media-archive/scan", cookie))
	require.Equal(t, http.StatusAccepted, scan.Code, scan.Body.String())
	require.Eventually(t, func() bool {
		srv.archiveMu.Lock()
		defer srv.archiveMu.Unlock()
		return srv.archiveSnapshot.ScannedAt != nil
	}, time.Second, time.Millisecond)
	inventory := serve(srv, requestFor("GET /api/v1/media-archive", cookie))
	require.Equal(t, http.StatusOK, inventory.Code)
	assert.Contains(t, inventory.Body.String(), `"objects":[{"name":"show/ep.mp3"`)
	assert.Contains(t, inventory.Body.String(), `"findings":[{"kind":"staged","name":"show/ep.mp3.tmp-1"`)
	assert.Contains(t, inventory.Body.String(), `"finding_counts":{"staged":1}`)
}

const cleanupRoute = "POST /api/v1/feeds/show/archive/cleanup"

func TestStorageCleanupRunsOnlyThroughItsPlanAndTheTypedFeedID(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	archive := srv.opts.Archive.(*fakeArchive)
	archive.candidates = []string{"old-1", "old-2"}

	rec := serve(srv, requestFor("GET /api/v1/feeds/show/archive/cleanup-preview", cookie))
	seal := readSeal(t, rec)
	assert.Equal(t, "show", seal.Confirm, "a cleanup is confirmed with the feed ID")
	assert.Contains(t, rec.Body.String(), `"candidates":[{"episode_id":"old-1"`, "the seal sits beside the plan")
	assertTypedRefusals(t, srv, cleanupRoute, cookie, seal, archive.ran)

	other := serve(srv, requestFor("GET /api/v1/feeds/news/archive/cleanup-preview", cookie))
	otherSeal := readSeal(t, other)
	rec = sendJSON(t, srv, cleanupRoute, cookie, map[string]string{"token": otherSeal.Token, "confirm": "show"})
	assert.Equal(t, http.StatusConflict, rec.Code, "another feed's plan does not clean this one")
	rec = sendJSON(t, srv, cleanupRoute, cookie, map[string]string{"token": seal.Token, "confirm": "news"})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "another feed's ID does not confirm this one")

	archive.mu.Lock()
	archive.candidates = append(archive.candidates, "old-3")
	archive.mu.Unlock()
	rec = sendJSON(t, srv, cleanupRoute, cookie, map[string]string{"token": seal.Token, "confirm": "show"})
	assert.Equal(t, http.StatusConflict, rec.Code, "a new candidate makes the plan stale")
	assert.Zero(t, archive.ran())

	seal = readSeal(t, serve(srv, requestFor("GET /api/v1/feeds/show/archive/cleanup-preview", cookie)))
	rec = sendJSON(t, srv, cleanupRoute, cookie, map[string]string{"token": seal.Token, "confirm": "show"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"deleted":3,"bytes":15}`, rec.Body.String())
	assert.Equal(t, 1, archive.ran())

	rec = sendJSON(t, srv, cleanupRoute, cookie, map[string]string{"token": seal.Token, "confirm": "show"})
	assert.Equal(t, http.StatusConflict, rec.Code, "a used plan is stale: the candidates are gone")
	rec = sendJSON(t, srv, "POST /api/v1/feeds/missing/archive/cleanup", cookie, map[string]string{"token": seal.Token, "confirm": "missing"})
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestStorageCleanupIsForAdministratorsOnly(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	archive := srv.opts.Archive.(*fakeArchive)
	archive.candidates = []string{"old-1"}
	seal := readSeal(t, serve(srv, requestFor("GET /api/v1/feeds/show/archive/cleanup-preview", signIn(authz.RoleAdministrator))))
	rec := sendJSON(t, srv, cleanupRoute, signIn(authz.RoleListener), map[string]string{"token": seal.Token, "confirm": "show"})
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Zero(t, archive.ran())
}

func TestConcurrentCleanupsOfOnePlanRunOnce(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	archive := srv.opts.Archive.(*fakeArchive)
	archive.candidates = []string{"old-1"}
	seal := readSeal(t, serve(srv, requestFor("GET /api/v1/feeds/show/archive/cleanup-preview", cookie)))
	body := `{"token":"` + seal.Token + `","confirm":"show"}`

	var wg sync.WaitGroup
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := requestFor(cleanupRoute, cookie)
			req.Body = io.NopCloser(strings.NewReader(body))
			codes <- serve(srv, req).Code
		}()
	}
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	assert.Equal(t, map[int]int{http.StatusOK: 1, http.StatusConflict: 7}, counts, "the first cleanup makes the shared plan stale")
	assert.Equal(t, 1, archive.ran())
}
