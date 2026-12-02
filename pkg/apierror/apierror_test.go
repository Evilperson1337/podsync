package apierror

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/authz"
)

type body struct {
	Error         Error  `json:"error"`
	CorrelationID string `json:"correlation_id"`
}

func serveError(t *testing.T, err error, header string) (*httptest.ResponseRecorder, body) {
	t.Helper()
	handler := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Write(w, r, err)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feeds", nil)
	if header != "" {
		req.Header.Set(CorrelationHeader, header)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var b body
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &b))
	return rec, b
}

func TestUnauthenticatedAndForbiddenAreDistinct(t *testing.T) {
	rec, b := serveError(t, authz.ErrUnauthenticated, "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, KindUnauthenticated, b.Error.Kind)

	rec, b = serveError(t, fmt.Errorf("wrapped: %w", authz.ErrForbidden), "")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, KindForbidden, b.Error.Kind)
}

func TestConflictsCarryTheCurrentRevision(t *testing.T) {
	rec, b := serveError(t, Conflict("feed changed", "7"), "")
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "7", b.Error.CurrentRevision)

	rec, b = serveError(t, PreconditionFailed("If-Match does not match", "8"), "")
	assert.Equal(t, http.StatusPreconditionFailed, rec.Code)
	assert.Equal(t, "8", b.Error.CurrentRevision)
}

func TestMaintenanceIsA503WithState(t *testing.T) {
	rec, b := serveError(t, Maintenance("restore in progress"), "")
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.True(t, b.Error.Maintenance)
	assert.Equal(t, "60", rec.Header().Get("Retry-After"))
}

func TestInvalidCarriesFieldErrors(t *testing.T) {
	rec, b := serveError(t, Invalid("configuration is invalid", map[string]string{"feeds.news.url": "is required"}), "")
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "is required", b.Error.Fields["feeds.news.url"])
}

func TestUntypedErrorsDoNotLeak(t *testing.T) {
	rec, b := serveError(t, errors.New("open /secret/path: permission denied"), "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Equal(t, KindInternal, b.Error.Kind)
	assert.NotContains(t, rec.Body.String(), "/secret/path")
}

func TestEveryFailureCarriesACorrelationID(t *testing.T) {
	rec, b := serveError(t, authz.ErrForbidden, "")
	assert.NotEmpty(t, b.CorrelationID)
	assert.Equal(t, b.CorrelationID, rec.Header().Get(CorrelationHeader))

	// A well-formed ID from the caller is kept.
	_, b = serveError(t, authz.ErrForbidden, "req-12345678")
	assert.Equal(t, "req-12345678", b.CorrelationID)

	// A malformed one is replaced.
	_, b = serveError(t, authz.ErrForbidden, "bad id\nwith newline")
	assert.NotEqual(t, "bad id\nwith newline", b.CorrelationID)
	assert.NotEmpty(t, b.CorrelationID)

	// Write outside the middleware still sends one.
	rec = httptest.NewRecorder()
	Write(rec, httptest.NewRequest(http.MethodGet, "/", nil), authz.ErrForbidden)
	assert.NotEmpty(t, rec.Header().Get(CorrelationHeader))
}
