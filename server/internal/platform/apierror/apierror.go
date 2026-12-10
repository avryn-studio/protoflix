// Package apierror defines the structured error returned by the HTTP API.
//
// The body follows RFC 9457 (application/problem+json) with two extensions:
// a stable machine-readable "code" that clients switch on, and the
// "correlation_id" of the request so an admin can find it in the logs.
// Internal details (arguments, paths, stack traces) are never included.
package apierror

import (
	"encoding/json"
	"net/http"
)

// Code is a stable error code. Codes are part of the public contract:
// never rename one, only add new ones.
type Code string

// Stable codes. Keep in sync with api/openapi.yaml.
const (
	CodeUnauthenticated       Code = "unauthenticated"
	CodeForbidden             Code = "forbidden"
	CodeNotFound              Code = "not_found"
	CodeMethodNotAllowed      Code = "method_not_allowed"
	CodeBadRequest            Code = "bad_request"
	CodeMediaUnavailable      Code = "media_unavailable"
	CodeStorageOffline        Code = "storage_offline"
	CodeNoCompatibleProfile   Code = "no_compatible_profile"
	CodeTranscoderUnavailable Code = "transcoder_unavailable"
	CodeResourcesExhausted    Code = "resources_exhausted"
	CodeSessionLimitReached   Code = "session_limit_reached"
	CodeUnavailable           Code = "unavailable"
	CodeInternal              Code = "internal"
	// CodeHTTPSRequired: a password from outside the home over plain HTTP.
	CodeHTTPSRequired Code = "https_required"
)

// ContentType is the media type of error bodies.
const ContentType = "application/problem+json"

// Problem is the error body.
type Problem struct {
	Type          string `json:"type"`
	Title         string `json:"title"`
	Status        int    `json:"status"`
	Code          Code   `json:"code"`
	Detail        string `json:"detail,omitempty"`
	CorrelationID string `json:"correlation_id,omitempty"`
	// Errors maps invalid request fields to a message (validation_failed).
	Errors map[string]string `json:"errors,omitempty"`
	// ErrorCodes gives, for the fields that have one, a stable code of the
	// refusal: a client says it in its language from the code, not from
	// Errors' English (V2, administration).
	ErrorCodes map[string]string `json:"error_codes,omitempty"`
}

// New builds a problem. title must be safe to show to any client.
func New(status int, code Code, title string) Problem {
	return Problem{
		Type:   "https://protoflix.invalid/problems/" + string(code),
		Title:  title,
		Status: status,
		Code:   code,
	}
}

// Write sends p with the correlation ID set.
func Write(w http.ResponseWriter, correlationID string, p Problem) {
	p.CorrelationID = correlationID
	w.Header().Set("Content-Type", ContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}
