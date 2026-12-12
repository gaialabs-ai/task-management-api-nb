// Package apperrors defines the typed errors shared by services and handlers.
package apperrors

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors. Wrap them with fmt.Errorf("...: %w", ErrNotFound) and test
// with errors.Is.
var (
	ErrNotFound   = errors.New("not found")
	ErrValidation = errors.New("validation failed")
)

// FieldError describes a validation problem for a single field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError carries one or more field-level validation failures.
// It matches ErrValidation via errors.Is.
type ValidationError struct {
	Fields []FieldError
}

// NewValidationError builds a ValidationError from the given field errors.
func NewValidationError(fields ...FieldError) *ValidationError {
	return &ValidationError{Fields: fields}
}

// NewFieldValidationError builds a ValidationError for a single field.
func NewFieldValidationError(field, message string) *ValidationError {
	return NewValidationError(FieldError{Field: field, Message: message})
}

// Error implements error.
func (e *ValidationError) Error() string {
	if e == nil || len(e.Fields) == 0 {
		return ErrValidation.Error()
	}
	parts := make([]string, 0, len(e.Fields))
	for _, f := range e.Fields {
		if f.Field == "" {
			parts = append(parts, f.Message)
		} else {
			parts = append(parts, f.Field+": "+f.Message)
		}
	}
	return ErrValidation.Error() + ": " + strings.Join(parts, "; ")
}

// Is reports whether target is ErrValidation.
func (e *ValidationError) Is(target error) bool {
	return target == ErrValidation
}

// Unwrap returns the ErrValidation sentinel.
func (e *ValidationError) Unwrap() error {
	return ErrValidation
}

// NotFound returns an error wrapping ErrNotFound with a readable message,
// e.g. NotFound("task", id) -> "task with ID <id> not found".
func NotFound(resource, id string) error {
	return fmt.Errorf("%s with ID %s %w", resource, id, ErrNotFound)
}

// NotFoundOn is like NotFound for a resource scoped to a parent, e.g.
// NotFoundOn("comment", cid, "task", tid) -> "comment with ID <cid> not found on task <tid>".
func NotFoundOn(resource, id, parent, parentID string) error {
	return fmt.Errorf("%s with ID %s %w on %s %s", resource, id, ErrNotFound, parent, parentID)
}
