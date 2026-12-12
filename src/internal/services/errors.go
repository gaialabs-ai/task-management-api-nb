package services

import (
	"errors"
	"fmt"
)

// Sentinel errors. Concrete errors returned by the services match them via
// errors.Is and can be inspected with errors.As for details.
var (
	// ErrNotFound matches any *NotFoundError.
	ErrNotFound = errors.New("not found")
	// ErrValidation matches any *ValidationError.
	ErrValidation = errors.New("validation failed")
)

// NotFoundError reports that a resource (task or comment) does not exist.
type NotFoundError struct {
	Resource string
	ID       string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s with ID %s not found", e.Resource, e.ID)
}

// Is makes errors.Is(err, ErrNotFound) succeed.
func (e *NotFoundError) Is(target error) bool { return target == ErrNotFound }

// ValidationError reports a domain rule violation on a specific field.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid %s: %s", e.Field, e.Message)
}

// Is makes errors.Is(err, ErrValidation) succeed.
func (e *ValidationError) Is(target error) bool { return target == ErrValidation }

func newNotFound(resource, id string) error { return &NotFoundError{Resource: resource, ID: id} }

func newValidation(field, message string) error {
	return &ValidationError{Field: field, Message: message}
}
