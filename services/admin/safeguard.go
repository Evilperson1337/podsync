package admin

import (
	"errors"
	"net/http"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/safeguard"
)

// checkSafeguard runs the shared destructive-action check (pkg/safeguard) and writes its refusal.
// A missing plan, confirmation text or confirm flag is a 422 naming the field; a stale token is a
// 409. It reports whether the action may run.
func checkSafeguard(w http.ResponseWriter, r *http.Request, seal safeguard.Seal, req safeguard.Request) bool {
	err := seal.Check(req)
	switch {
	case err == nil:
		return true
	case errors.Is(err, safeguard.ErrNoPlan):
		apierror.Write(w, r, apierror.Invalid("Review the dry-run plan first. Nothing was changed.", map[string]string{"token": "required"}))
	case errors.Is(err, safeguard.ErrNotTyped):
		apierror.Write(w, r, apierror.Invalid("Type "+seal.Confirm+" exactly to confirm. Nothing was changed.", map[string]string{"confirm": "does not match"}))
	case errors.Is(err, safeguard.ErrNotConfirmed):
		apierror.Write(w, r, apierror.Invalid("Confirm the action. Nothing was changed.", map[string]string{"confirmed": "required"}))
	default:
		apierror.Write(w, r, apierror.Conflict("The plan changed since it was shown. Review it again. Nothing was changed.", ""))
	}
	return false
}
