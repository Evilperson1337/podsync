package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMeReportsSetup checks /api/me tells the UI to open the first-run Setup view only for the
// process that created the configuration.
func TestMeReportsSetup(t *testing.T) {
	for _, setup := range []bool{true, false} {
		cfg := proxyConfig()
		cfg.ApplyDefaults()
		require.NoError(t, cfg.Validate())
		srv, err := New(Options{Config: cfg, Runtime: fakeRuntime{}, Version: "test", Setup: setup})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = "10.0.0.2:1"
		req.Header.Set("Remote-User", "alice")
		rec := serve(srv, req)
		require.Equal(t, http.StatusOK, rec.Code)

		var me meResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
		assert.Equal(t, setup, me.Setup)
	}
}
