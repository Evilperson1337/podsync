// Package safeguard is the one check every destructive and consequential action runs before it
// changes anything (decision 0017). The server computes a dry-run plan and seals it with a token, a
// hash of the plan's contents. To run the action, the request echoes the token and, for a
// destructive action, the confirmation text typed exactly; a consequential action sends a confirm
// flag instead. The action recomputes its plan, so a token from a plan that has since changed is
// stale and the action is refused.
package safeguard

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// Seal is the part of a dry-run plan that a request must echo back. Plans embed it, so its fields
// sit beside the plan's own in JSON.
type Seal struct {
	// Token is the SHA-256 of the plan's contents.
	Token string `json:"token"`
	// Confirm is the exact text a destructive action needs typed; it is empty for a plain
	// confirmation.
	Confirm string `json:"confirm,omitempty"`
}

// Request is what a client sends to run an action.
type Request struct {
	Token     string `json:"token"`
	Confirm   string `json:"confirm"`
	Confirmed bool   `json:"confirmed"`
}

// The refusals. ErrStale is a conflict; the others mean the request is incomplete.
var (
	ErrNoPlan       = errors.New("review the dry-run plan first")
	ErrNotTyped     = errors.New("the confirmation text does not match")
	ErrNotConfirmed = errors.New("confirm the action")
	ErrStale        = errors.New("the plan changed since it was shown; review it again")
)

// Typed seals contents for a destructive action that runs only when confirm is typed exactly.
// contents must not include the seal itself.
func Typed(contents any, confirm string) (Seal, error) {
	token, err := tokenOf(contents)
	return Seal{Token: token, Confirm: confirm}, err
}

// Plain seals contents for a consequential action that needs a confirm flag and no typed text.
func Plain(contents any) (Seal, error) {
	token, err := tokenOf(contents)
	return Seal{Token: token}, err
}

func tokenOf(contents any) (string, error) {
	data, err := json.Marshal(contents)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

// Check accepts req only for the plan s seals as it is now. A typed seal needs Confirm to match
// exactly (case and spaces included); a plain seal needs Confirmed.
func (s Seal) Check(req Request) error {
	if req.Token == "" {
		return ErrNoPlan
	}
	if s.Confirm != "" {
		if subtle.ConstantTimeCompare([]byte(req.Confirm), []byte(s.Confirm)) != 1 {
			return ErrNotTyped
		}
	} else if !req.Confirmed {
		return ErrNotConfirmed
	}
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(s.Token)) != 1 {
		return ErrStale
	}
	return nil
}
