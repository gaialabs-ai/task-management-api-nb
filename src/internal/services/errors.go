package services

import "errors"

// Sentinel errors returned by the services. Handlers map them to HTTP
// statuses with errors.Is.
var (
	// ErrTaskNotFound is returned when a task does not exist.
	ErrTaskNotFound = errors.New("task not found")

	// ErrTaskNotArchivable is returned when archiving a task whose status is
	// neither completed nor cancelled.
	ErrTaskNotArchivable = errors.New("only completed or cancelled tasks can be archived")
)
