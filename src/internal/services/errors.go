package services

import "errors"

// Sentinel errors returned by the services. Callers classify them with errors.Is.
var (
	// ErrTaskNotFound is returned when a task ID does not exist.
	ErrTaskNotFound = errors.New("task not found")
	// ErrCommentNotFound is returned when a comment ID does not exist on the task.
	ErrCommentNotFound = errors.New("comment not found")
	// ErrInvalidInput is returned when a request value is rejected by business rules.
	ErrInvalidInput = errors.New("invalid input")
)

// classified is an error with a human-readable message that unwraps to a sentinel.
type classified struct {
	sentinel error
	msg      string
}

func (e *classified) Error() string { return e.msg }
func (e *classified) Unwrap() error { return e.sentinel }

func newError(sentinel error, msg string) error {
	return &classified{sentinel: sentinel, msg: msg}
}
