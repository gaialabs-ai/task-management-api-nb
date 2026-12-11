package services

import (
	"context"
	"reflect"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

// recordAudit appends an entry for task id. Entries without changes (no-op
// updates) are still recorded so every mutation has exactly one entry.
func (s *TaskService) recordAudit(ctx context.Context, id string, action audit.Action, changes []audit.Change) {
	if changes == nil {
		changes = []audit.Change{}
	}
	s.audit.Append(audit.Entry{
		TaskID:    id,
		Action:    action,
		Actor:     audit.ActorFrom(ctx),
		Timestamp: time.Now().UTC(),
		Changes:   changes,
	})
}

// auditFields lists the tracked task fields in a stable order.
func auditFields(t *models.Task) []audit.Change {
	if t == nil {
		return nil
	}
	val := func(p *time.Time) any {
		if p == nil {
			return nil
		}
		return *p
	}
	var assigned any
	if t.AssignedTo != nil {
		assigned = *t.AssignedTo
	}
	return []audit.Change{
		{Field: "title", New: t.Title},
		{Field: "description", New: t.Description},
		{Field: "status", New: string(t.Status)},
		{Field: "priority", New: string(t.Priority)},
		{Field: "tags", New: append([]string{}, t.Tags...)},
		{Field: "assigned_to", New: assigned},
		{Field: "due_date", New: val(t.DueDate)},
		{Field: "completed_at", New: val(t.CompletedAt)},
	}
}

// diffTasks returns per-field changes between before and after. A nil before
// means creation (old values nil); a nil after means deletion (new values nil).
// Fields that did not change are omitted.
func diffTasks(before, after *models.Task) []audit.Change {
	oldF, newF := auditFields(before), auditFields(after)
	ref := oldF
	if ref == nil {
		ref = newF
	}
	var out []audit.Change
	for i, r := range ref {
		c := audit.Change{Field: r.Field}
		if oldF != nil {
			c.Old = oldF[i].New
		}
		if newF != nil {
			c.New = newF[i].New
		}
		if before != nil && after != nil && reflect.DeepEqual(c.Old, c.New) {
			continue
		}
		out = append(out, c)
	}
	return out
}
