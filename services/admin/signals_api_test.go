package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/stretchr/testify/require"
)

func TestSignalRulesAPIRejectsExpressionsAndUnknownTypes(t *testing.T) {
	store, _, err := mgmtstore.Open(context.Background(), filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	srv := &Server{opts: Options{Signals: store}}
	for _, body := range []string{
		`{"name":"x","types":["update_failed"],"min_severity":"warning","enabled":true,"expression":"feed == x"}`,
		`{"name":"x","types":["arbitrary"],"min_severity":"warning","enabled":true}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/signals/rules", strings.NewReader(body))
		rec := httptest.NewRecorder()
		srv.handleSaveSignalRule(rec, req)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	}
	rules, err := store.ListSignalRules(context.Background())
	require.NoError(t, err)
	require.Empty(t, rules)
}
