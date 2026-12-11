// Package apierror defines the typed error used across services and HTTP
// handlers, together with the single writer that renders it as the JSON error
// envelope:
//
//	{"error": {"code": "...", "message": "...", "details": [{"field": "...", "message": "..."}]}}
package apierror

import "net/http"

// Machine-readable error codes returned in the envelope.
const (
	CodeNotFound         = "NOT_FOUND"
	CodeValidation       = "VALIDATION_ERROR"
	CodeInvalidJSON      = "INVALID_JSON"
	CodeBadRequest       = "BAD_REQUEST"
	CodeMethodNotAllowed = "METHOD_NOT_ALLOWED"
	CodeInternal         = "INTERNAL_ERROR"
)

// FieldError describes a validation problem with a single field, query
// parameter or path parameter.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error is a typed API error. It carries the machine-readable code, a human
// readable message, optional field-level details and the HTTP status code.
type Error struct {
	Code    string
	Message string
	Details []FieldError
	Status  int

	cause error
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Message
}

// Unwrap returns the underlying cause (only set for internal errors). The
// cause is never rendered to clients.
func (e *Error) Unwrap() error {
	return e.cause
}

// NotFound returns a 404 NOT_FOUND error.
func NotFound(message string) *Error {
	return &Error{Code: CodeNotFound, Message: message, Status: http.StatusNotFound}
}

// Validation returns a 400 VALIDATION_ERROR with optional field-level details.
func Validation(message string, details ...FieldError) *Error {
	return &Error{
		Code:    CodeValidation,
		Message: message,
		Details: details,
		Status:  http.StatusBadRequest,
	}
}

// BadRequest returns a generic 400 BAD_REQUEST error.
func BadRequest(message string, details ...FieldError) *Error {
	return &Error{
		Code:    CodeBadRequest,
		Message: message,
		Details: details,
		Status:  http.StatusBadRequest,
	}
}

// MalformedJSON returns a 400 INVALID_JSON error, used for empty bodies,
// syntactically invalid JSON and JSON values of the wrong type.
func MalformedJSON(message string, details ...FieldError) *Error {
	return &Error{
		Code:    CodeInvalidJSON,
		Message: message,
		Details: details,
		Status:  http.StatusBadRequest,
	}
}

// MethodNotAllowed returns a 405 METHOD_NOT_ALLOWED error.
func MethodNotAllowed(message string) *Error {
	return &Error{
		Code:    CodeMethodNotAllowed,
		Message: message,
		Status:  http.StatusMethodNotAllowed,
	}
}

// Internal returns a 500 INTERNAL_ERROR. The cause (which may be nil) is kept
// for logging and errors.Unwrap but is never sent to the client.
func Internal(cause error) *Error {
	return &Error{
		Code:    CodeInternal,
		Message: "an internal error occurred",
		Status:  http.StatusInternalServerError,
		cause:   cause,
	}
}
