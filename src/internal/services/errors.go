package services

import (
	"errors"
	"fmt"
)

// Sentinel errors returned by the services. Handlers map them to HTTP
// statuses with errors.Is; callers must never inspect error text.
var (
	// ErrTaskNotFound is returned when a task ID does not exist.
	ErrTaskNotFound = errors.New("task not found")
	// ErrCommentNotFound is returned when a comment ID does not exist on a task.
	ErrCommentNotFound = errors.New("comment not found")
	// ErrInvalidInput is returned when a request carries an invalid value.
	ErrInvalidInput = errors.New("invalid input")
	// ErrTaskNotArchivable is returned when archiving a task that is not completed or cancelled.
	ErrTaskNotArchivable = errors.New("task not archivable")
)

// sentinelError carries the client-facing message while matching its sentinel via errors.Is.
type sentinelError struct {
	msg      string
	sentinel error
}

func (e *sentinelError) Error() string { return e.msg }
func (e *sentinelError) Unwrap() error { return e.sentinel }

func newError(sentinel error, format string, args ...any) error {
	return &sentinelError{msg: fmt.Sprintf(format, args...), sentinel: sentinel}
}

// errTaskNotFound is the not-found error for a task ID.
func errTaskNotFound(id string) error {
	return newError(ErrTaskNotFound, "task with ID %s not found", id)
}
