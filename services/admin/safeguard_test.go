package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/safeguard"
)

// sendJSON is requestFor with body as the JSON request body.
func sendJSON(t *testing.T, srv *Server, pattern string, cookie *http.Cookie, body any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	require.NoError(t, err)
	req := requestFor(pattern, cookie)
	req.Body = io.NopCloser(strings.NewReader(string(data)))
	return serve(srv, req)
}

// readSeal reads a dry-run plan's seal.
func readSeal(t *testing.T, rec *httptest.ResponseRecorder) safeguard.Seal {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var seal safeguard.Seal
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &seal))
	require.Len(t, seal.Token, 64, "every plan carries a token")
	return seal
}

// assertTypedRefusals sends route every incomplete or wrong request for a typed seal and checks
// that each is refused with nothing run: no plan, no typed text, a near miss of the text, a confirm
// flag in place of the text, and a stale token. ran reports how often the action ran.
func assertTypedRefusals(t *testing.T, srv *Server, route string, cookie *http.Cookie, seal safeguard.Seal, ran func() int) {
	t.Helper()
	require.NotEmpty(t, seal.Confirm, "a destructive plan says what to type")
	field := func(rec *httptest.ResponseRecorder) map[string]string {
		var body struct {
			Error apierror.Error `json:"error"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
		return body.Error.Fields
	}

	rec := sendJSON(t, srv, route, cookie, map[string]any{})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "no plan: %s", rec.Body.String())
	assert.Equal(t, map[string]string{"token": "required"}, field(rec))

	rec = sendJSON(t, srv, route, cookie, safeguard.Request{Confirm: seal.Confirm})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "typed text without the plan's token")

	for _, typed := range []string{"", strings.ToUpper(seal.Confirm), seal.Confirm + " ", " " + seal.Confirm, seal.Confirm[:len(seal.Confirm)-1], seal.Confirm + "x"} {
		rec = sendJSON(t, srv, route, cookie, safeguard.Request{Token: seal.Token, Confirm: typed})
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "typed %q: %s", typed, rec.Body.String())
		assert.Contains(t, field(rec), "confirm", typed)
	}
	rec = sendJSON(t, srv, route, cookie, safeguard.Request{Token: seal.Token, Confirmed: true})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "a confirm flag does not replace the typed text")

	rec = sendJSON(t, srv, route, cookie, safeguard.Request{Token: strings.Repeat("0", 64), Confirm: seal.Confirm})
	assert.Equal(t, http.StatusConflict, rec.Code, "stale token: %s", rec.Body.String())
	assert.Equal(t, apierror.KindConflict, errorKind(t, rec))

	assert.Zero(t, ran(), "no refused request ran the action")
}

// assertPlainRefusals checks that a consequential action is refused without its token, without the
// confirm flag, and with a stale token, with nothing run.
func assertPlainRefusals(t *testing.T, srv *Server, route string, cookie *http.Cookie, token string, ran func() int) {
	t.Helper()
	require.Len(t, token, 64)
	rec := sendJSON(t, srv, route, cookie, map[string]any{"confirmed": true})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "no token: %s", rec.Body.String())
	rec = sendJSON(t, srv, route, cookie, map[string]any{"token": token})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "no confirm flag: %s", rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"confirmed":"required"`)
	rec = sendJSON(t, srv, route, cookie, map[string]any{"token": strings.Repeat("0", 64), "confirmed": true})
	assert.Equal(t, http.StatusConflict, rec.Code, "stale token: %s", rec.Body.String())
	assert.Zero(t, ran(), "no refused request ran the action")
}
