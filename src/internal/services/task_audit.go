package services

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

// Option configures a TaskService.
type Option func(*TaskService)

// WithAuditStore makes the service record events in store instead of a fresh
// in-memory store.
func WithAuditStore(store audit.AuditStore) Option {
	return func(s *TaskService) { s.audit = store }
}

// AuditStore returns the store the service records events in.
func (s *TaskService) AuditStore() audit.AuditStore { return s.audit }

// auditFields is the ordered field-level view of a task that is diffed into
// audit changes. Values are copies, JSON-friendly, and nil when unset.
func auditFields(t *models.Task) []audit.Change {
	var assigned, due, completed any
	if t.AssignedTo != nil {
		assigned = *t.AssignedTo
	}
	if t.DueDate != nil {
		due = *t.DueDate
	}
	if t.CompletedAt != nil {
		completed = *t.CompletedAt
	}
	return []audit.Change{
		{Field: "title", New: t.Title},
		{Field: "description", New: t.Description},
		{Field: "status", New: string(t.Status)},
		{Field: "priority", New: string(t.Priority)},
		{Field: "tags", New: append([]string{}, t.Tags...)},
		{Field: "assigned_to", New: assigned},
		{Field: "due_date", New: due},
		{Field: "completed_at", New: completed},
	}
}

// diffTasks returns one Change per field that differs between before and
// after. A nil before means creation (every field is new, Old is nil); a nil
// after means deletion (every field is old, New is nil).
func diffTasks(before, after *models.Task) []audit.Change {
	changes := []audit.Change{}
	switch {
	case before == nil || after == nil:
		t, creating := after, true
		if before != nil {
			t, creating = before, false
		}
		for _, f := range auditFields(t) {
			c := audit.Change{Field: f.Field}
			if creating {
				c.New = f.New
			} else {
				c.Old = f.New
			}
			changes = append(changes, c)
		}
	default:
		oldF, newF := auditFields(before), auditFields(after)
		for i := range oldF {
			if !reflect.DeepEqual(oldF[i].New, newF[i].New) {
				changes = append(changes, audit.Change{Field: oldF[i].Field, Old: oldF[i].New, New: newF[i].New})
			}
		}
	}
	return changes
}

// record appends one audit event. Callers hold s.mu so the event and the
// mutation are one atomic step; they must append before applying the mutation
// and abort if it fails. Failures are logged and wrapped here.
func (s *TaskService) record(ctx context.Context, action audit.Action, taskID string, changes []audit.Change) error {
	if s.audit == nil {
		return nil
	}
	_, err := s.audit.Append(audit.Event{
		TaskID:    taskID,
		Action:    action,
		Actor:     audit.ActorFromContext(ctx),
		Timestamp: time.Now(),
		RequestID: logging.RequestID(ctx),
		Changes:   changes,
	})
	if err != nil {
		logging.FromContext(ctx).Error("audit append failed", slog.String("task_id", taskID), slog.String("error", err.Error()))
		return fmt.Errorf("record audit event: %w", err)
	}
	return nil
}
