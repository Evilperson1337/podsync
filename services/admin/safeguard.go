package admin

import (
	"errors"
	"net/http"

	"github.com/mxpv/podsync/pkg/apierror"
	"github.com/mxpv/podsync/pkg/safeguard"
)

// checkSafeguard runs the shared destructive-action check (pkg/safeguard) and writes its refusal.
// It reports whether the action may run.
func checkSafeguard(w http.ResponseWriter, r *http.Request, seal safeguard.Seal, req safeguard.Request) bool {
	if refusal := safeguardRefusal(seal, seal.Check(req)); refusal != nil {
		apierror.Write(w, r, refusal)
		return false
	}
	return true
}

// safeguardRefusal types a safeguard refusal: a missing plan, confirmation text or confirm flag is a
// 422 naming the field, and a stale token is a 409. Any other error, nil included, gives nil.
func safeguardRefusal(seal safeguard.Seal, err error) *apierror.Error {
	switch {
	case errors.Is(err, safeguard.ErrNoPlan):
		return apierror.Invalid("Review the dry-run plan first. Nothing was changed.", map[string]string{"token": "required"})
	case errors.Is(err, safeguard.ErrNotTyped):
		return apierror.Invalid("Type "+seal.Confirm+" exactly to confirm. Nothing was changed.", map[string]string{"confirm": "does not match"})
	case errors.Is(err, safeguard.ErrNotConfirmed):
		return apierror.Invalid("Confirm the action. Nothing was changed.", map[string]string{"confirmed": "required"})
	case errors.Is(err, safeguard.ErrStale):
		return apierror.Conflict("The plan changed since it was shown. Review it again. Nothing was changed.", "")
	}
	return nil
}
