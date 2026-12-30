package services

import (
	"log"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

// Notifier sends notifications about task events
type Notifier interface {
	// NotifyTaskAssigned is called after a task has been assigned to a user
	NotifyTaskAssigned(task models.Task) error
}

// LogNotifier is the default Notifier; it writes assignment notifications to the standard logger
type LogNotifier struct{}

// NotifyTaskAssigned logs the task id, title and assignee
func (LogNotifier) NotifyTaskAssigned(task models.Task) error {
	assignee := ""
	if task.AssignedTo != nil {
		assignee = *task.AssignedTo
	}
	log.Printf("task assigned: id=%s title=%q assigned_to=%s", task.ID, task.Title, assignee)
	return nil
}
