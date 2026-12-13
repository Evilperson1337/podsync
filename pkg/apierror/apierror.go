// Package apierror is the error contract for Podsync's JSON APIs: a typed kind for every failure,
// distinct 401 and 403, revision conflicts on 409 and 412, maintenance on 503, field-level
// validation errors, and a correlation ID on every response. See
// design/ui-redesign/specifications/architecture-and-api.md.
package apierror

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/mxpv/podsync/pkg/authz"
)

// Kind names a class of failure. Each kind has one HTTP status.
type Kind string

const (
	KindUnauthenticated     Kind = "unauthenticated"      // 401: sign in first
	KindForbidden           Kind = "forbidden"            // 403: signed in, but not allowed
	KindNotFound            Kind = "not_found"            // 404
	KindConflict            Kind = "conflict"             // 409: the resource changed; see CurrentRevision
	KindPreconditionFailed  Kind = "precondition_failed"  // 412: If-Match did not match; see CurrentRevision
	KindInvalid             Kind = "invalid"              // 422: see Fields
	KindUnavailable         Kind = "unavailable"          // 503: see Maintenance
	KindRateLimited         Kind = "rate_limited"         // 429: too many attempts; try later
	KindInsufficientStorage Kind = "insufficient_storage" // 507: restore rehearsal space check
	KindInternal            Kind = "internal"             // 500
)

var statusByKind = map[Kind]int{
	KindUnauthenticated:     http.StatusUnauthorized,
	KindForbidden:           http.StatusForbidden,
	KindNotFound:            http.StatusNotFound,
	KindConflict:            http.StatusConflict,
	KindPreconditionFailed:  http.StatusPreconditionFailed,
	KindInvalid:             http.StatusUnprocessableEntity,
	KindUnavailable:         http.StatusServiceUnavailable,
	KindRateLimited:         http.StatusTooManyRequests,
	KindInternal:            http.StatusInternalServerError,
	KindInsufficientStorage: http.StatusInsufficientStorage,
}

// Status returns the HTTP status for a kind. Unknown kinds are internal errors.
func Status(kind Kind) int {
	if status, ok := statusByKind[kind]; ok {
		return status
	}
	return http.StatusInternalServerError
}

// Error is a typed API failure.
type Error struct {
	Kind    Kind   `json:"kind"`
	Message string `json:"message"`
	// Fields maps a field path, such as "feeds.news.url", to what is wrong with it.
	Fields map[string]string `json:"fields,omitempty"`
	// CurrentRevision is the revision the server holds, for conflicts and failed preconditions.
	CurrentRevision string `json:"current_revision,omitempty"`
	// Maintenance is true when the service is unavailable for planned maintenance.
	Maintenance bool `json:"maintenance,omitempty"`
	// RequiredBytes and AvailableBytes are the free space an insufficient_storage refusal needs
	// and what was found.
	RequiredBytes  uint64  `json:"required_bytes,omitempty"`
	AvailableBytes *uint64 `json:"available_bytes,omitempty"`
}

func (e *Error) Error() string { return string(e.Kind) + ": " + e.Message }

// Conflict reports that a resource changed since the caller read it.
func Conflict(message, currentRevision string) *Error {
	return &Error{Kind: KindConflict, Message: message, CurrentRevision: currentRevision}
}

// PreconditionFailed reports an If-Match that did not match.
func PreconditionFailed(message, currentRevision string) *Error {
	return &Error{Kind: KindPreconditionFailed, Message: message, CurrentRevision: currentRevision}
}

// Invalid reports field-level validation errors.
func Invalid(message string, fields map[string]string) *Error {
	return &Error{Kind: KindInvalid, Message: message, Fields: fields}
}

// Maintenance reports that the service is down for planned maintenance.
func Maintenance(message string) *Error {
	return &Error{Kind: KindUnavailable, Message: message, Maintenance: true}
}

// From converts any error to a typed Error. Authorization errors map to 401 and 403. An untyped
// error becomes a generic internal error, and its text is not sent to the client.
func From(err error) *Error {
	var typed *Error
	switch {
	case errors.As(err, &typed):
		return typed
	case errors.Is(err, authz.ErrUnauthenticated):
		return &Error{Kind: KindUnauthenticated, Message: authz.ErrUnauthenticated.Error()}
	case errors.Is(err, authz.ErrForbidden):
		return &Error{Kind: KindForbidden, Message: authz.ErrForbidden.Error()}
	default:
		return &Error{Kind: KindInternal, Message: "internal error"}
	}
}

// CorrelationHeader carries the correlation ID on requests and responses.
const CorrelationHeader = "X-Correlation-ID"

type correlationKey struct{}

var validCorrelationID = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

// Middleware gives every request a correlation ID. A well-formed ID from the client or a proxy is
// kept; otherwise a new one is generated. The ID is set on the response and the request context.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(CorrelationHeader)
		if !validCorrelationID.MatchString(id) {
			id = newCorrelationID()
		}
		w.Header().Set(CorrelationHeader, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), correlationKey{}, id)))
	})
}

// CorrelationID returns the request's correlation ID, or "" outside Middleware.
func CorrelationID(ctx context.Context) string {
	id, _ := ctx.Value(correlationKey{}).(string)
	return id
}

func newCorrelationID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "unavailable"
	}
	return hex.EncodeToString(b[:])
}

// response is the JSON body of every error.
type response struct {
	Error         *Error `json:"error"`
	CorrelationID string `json:"correlation_id"`
}

// Write sends err as a typed JSON error with the request's correlation ID. Outside Middleware a
// new ID is generated, so no failure goes out without one.
func Write(w http.ResponseWriter, r *http.Request, err error) {
	typed := From(err)
	id := CorrelationID(r.Context())
	if id == "" {
		id = newCorrelationID()
		w.Header().Set(CorrelationHeader, id)
	}
	if typed.Kind == KindUnavailable {
		w.Header().Set("Retry-After", "60")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(Status(typed.Kind))
	_ = json.NewEncoder(w).Encode(response{Error: typed, CorrelationID: id})
}
