package operation

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/authz"
)

// PrincipalFunc reads who is making a request from its context. Each server has its own.
type PrincipalFunc func(context.Context) authz.Principal

// ListHandler serves the operations the caller may see, newest first, as {"operations": [...]}.
// It does not depend on which server mounts it.
func ListHandler(reg *Registry, principal PrincipalFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := principal(r.Context())
		if err := authz.Authorize(p, authz.ActionReadOwn); err != nil {
			apierror.Write(w, r, err)
			return
		}
		writeJSON(w, map[string][]Operation{"operations": reg.List(p)})
	}
}

// GetHandler serves the operation named by the {id} path value. An operation the caller may not
// see is answered 404, the same as one that does not exist.
func GetHandler(reg *Registry, principal PrincipalFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := principal(r.Context())
		if err := authz.Authorize(p, authz.ActionReadOwn); err != nil {
			apierror.Write(w, r, err)
			return
		}
		op, ok := reg.Get(p, r.PathValue("id"))
		if !ok {
			apierror.Write(w, r, &apierror.Error{Kind: apierror.KindNotFound, Message: ErrNotFound.Error()})
			return
		}
		writeJSON(w, op)
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}
