package admin

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckFeedURL(t *testing.T) {
	srv := newEditorServer(t, sampleStore())
	check := func(link string) (int, feedURLCheck) {
		rec := serve(srv, editorRequest(http.MethodGet, "/api/feed-url?url="+url.QueryEscape(link), "", false))
		var result feedURLCheck
		if rec.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		}
		return rec.Code, result
	}

	code, result := check("https://www.youtube.com/channel/UCnmsAFGrFuGe0obW6tkEY6w")
	assert.Equal(t, http.StatusOK, code)
	assert.True(t, result.Valid)
	assert.Equal(t, "youtube", result.Provider)
	assert.Equal(t, "channel", result.Kind)

	_, result = check("https://rumble.com/c/example")
	assert.True(t, result.Valid)
	assert.Equal(t, "rumble", result.Provider)

	for _, bad := range []string{"notaurl", "https://example.com/some/page", "ftp://www.youtube.com/channel/UC1"} {
		_, result = check(bad)
		assert.False(t, result.Valid, bad)
		assert.NotEmpty(t, result.Error, bad)
	}

	code, _ = check("")
	assert.Equal(t, http.StatusBadRequest, code)
}
