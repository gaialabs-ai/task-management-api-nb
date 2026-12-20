// Package apperr defines the typed domain errors shared by services and
// handlers. Services return them (wrapped with %w when adding context) and the
// HTTP layer maps them onto the {error:{code,message}} envelope.
package apperr

import (
	"errors"
	"fmt"
)

var (
	// ErrNotFound marks a missing resource.
	ErrNotFound = errors.New("not found")
	// ErrValidation marks invalid input.
	ErrValidation = errors.New("validation failed")
)

// FieldError describes one invalid field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error is a domain error: a human-safe message, a kind sentinel
// (ErrNotFound or ErrValidation) reachable via errors.Is, and optional
// field-level details for validation failures.
type Error struct {
	Kind   error
	Msg    string
	Fields []FieldError
}

func (e *Error) Error() string { return e.Msg }

// Unwrap exposes the kind sentinel to errors.Is.
func (e *Error) Unwrap() error { return e.Kind }

// NotFound builds a not-found error with a formatted message.
func NotFound(format string, args ...interface{}) *Error {
	return &Error{Kind: ErrNotFound, Msg: fmt.Sprintf(format, args...)}
}

// Validation builds a validation error with a formatted message.
func Validation(format string, args ...interface{}) *Error {
	return &Error{Kind: ErrValidation, Msg: fmt.Sprintf(format, args...)}
}

// ValidationFields builds a validation error carrying field-level details.
func ValidationFields(msg string, fields ...FieldError) *Error {
	return &Error{Kind: ErrValidation, Msg: msg, Fields: fields}
}
