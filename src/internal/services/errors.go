package services

import "errors"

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
