package admin

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/authz"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/services/update"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeArchive struct{}

func (*fakeArchive) ArchiveInventory(context.Context, func(int, int)) ([]archive.Object, error) {
	return []archive.Object{{Object: fs.Object{Name: "show/ep.mp3", Size: 5}, SHA256: "checksum"}}, nil
}
func (*fakeArchive) ArchiveCleanupPreview(_ context.Context, id string) (update.CleanupPreview, error) {
	return update.CleanupPreview{FeedID: id, Candidates: []update.CleanupObject{}, Warning: "Preview only"}, nil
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
	assert.Equal(t, http.StatusMethodNotAllowed, serve(srv, requestFor("POST /api/v1/feeds/show/archive/cleanup", cookie)).Code, "no destructive cleanup endpoint exists")
}
