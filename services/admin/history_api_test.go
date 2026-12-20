package admin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
)

func TestHistoryRetentionIsAnAdminManagementSetting(t *testing.T) {
	srv, signIn := fullServer(t, nil)
	cookie := signIn(authz.RoleAdministrator)
	get := func() *httptest.ResponseRecorder {
		return serve(srv, requestFor("GET /api/v1/history/settings", cookie))
	}
	response := get()
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"retention_days":90`)

	put := func(body string) *httptest.ResponseRecorder {
		req := requestFor("PUT /api/v1/history/settings", cookie)
		req.Body = io.NopCloser(strings.NewReader(body))
		return serve(srv, req)
	}
	assert.Equal(t, http.StatusUnprocessableEntity, put(`{"retention_days":0}`).Code)
	assert.Equal(t, http.StatusOK, put(`{"retention_days":30}`).Code)
	assert.Contains(t, get().Body.String(), `"retention_days":30`)
}
