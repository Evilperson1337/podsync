package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mxpv/podsync/pkg/authz"
	"github.com/stretchr/testify/require"
)

func TestWebhookAPIRejectsLiteralURLsAndUnknownFields(t *testing.T) {
	server, signIn := fullServer(t, &fakeSignatureJobs{})
	cookie := signIn(authz.RoleAdministrator)
	request := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://admin.example.com/api/v1/webhooks", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(csrfHeader, "1")
		req.Header.Set("Origin", "http://admin.example.com")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		server.Handler.ServeHTTP(rec, req)
		return rec
	}
	require.Equal(t, http.StatusUnprocessableEntity, request(`{"name":"sink","url_ref":"https://example.com/?token=secret","enabled":true}`).Code)
	require.Equal(t, http.StatusUnprocessableEntity, request(`{"name":"sink","url_ref":"env:WEBHOOK_URL","expression":"1=1","enabled":true}`).Code)
	rec := request(`{"name":"sink","url_ref":"env:WEBHOOK_URL","enabled":true}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "secret")
}
