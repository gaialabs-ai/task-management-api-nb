package services

import (
	"context"
	"fmt"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
)

// ListAllForExport returns a snapshot (deep copies) of every task, optionally
// restricted to one status, in the deterministic base order (created_at asc,
// then ID asc). An unknown status yields a *pagination.ValidationError. The
// read lock is held only while copying, so callers can write the snapshot out
// without blocking mutations.
func (s *TaskService) ListAllForExport(ctx context.Context, status models.TaskStatus) ([]models.Task, error) {
	if status != "" && !status.IsValid() {
		err := pagination.NewValidationError("status", fmt.Sprintf("unknown status %q", status))
		logging.FromContext(ctx).Warn("task export rejected", "error", err)
		return nil, err
	}

	s.mu.RLock()
	tasks := make([]*models.Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		if status != "" && task.Status != status {
			continue
		}
		tasks = append(tasks, task)
	}
	sortTasks(tasks, models.SortOrderCreatedAtAsc)
	snapshot := make([]models.Task, len(tasks))
	for i, task := range tasks {
		snapshot[i] = cloneTask(task)
	}
	s.mu.RUnlock()

	logging.FromContext(ctx).Debug("tasks exported", "count", len(snapshot))
	return snapshot, nil
}

// cloneTask copies a task including its reference-typed fields.
func cloneTask(t *models.Task) models.Task {
	c := *t
	c.Tags = append([]string(nil), t.Tags...)
	if t.AssignedTo != nil {
		v := *t.AssignedTo
		c.AssignedTo = &v
	}
	if t.DueDate != nil {
		v := *t.DueDate
		c.DueDate = &v
	}
	if t.CompletedAt != nil {
		v := *t.CompletedAt
		c.CompletedAt = &v
	}
	return c
}
