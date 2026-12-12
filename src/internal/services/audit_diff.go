package services

import (
	"reflect"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

type fieldValue struct {
	name  string
	value interface{}
}

func timePtrValue(t *time.Time) interface{} {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func strPtrValue(s *string) interface{} {
	if s == nil {
		return nil
	}
	return *s
}

// auditedFieldNames is the fixed, ordered list of audited Task fields.
var auditedFieldNames = []string{"title", "description", "status", "priority", "tags", "assigned_to", "due_date", "completed_at"}

// auditedFields lists every audited Task field, in the order of
// auditedFieldNames, as plain comparable values (nil for unset). A new Task
// field must be added here and to auditedFieldNames to be audited. A nil task
// yields all-nil values.
func auditedFields(t *models.Task) []fieldValue {
	out := make([]fieldValue, len(auditedFieldNames))
	for i, n := range auditedFieldNames {
		out[i] = fieldValue{name: n}
	}
	if t == nil {
		return out
	}
	tags := make([]string, len(t.Tags))
	copy(tags, t.Tags)
	values := []interface{}{
		t.Title,
		t.Description,
		string(t.Status),
		string(t.Priority),
		tags,
		strPtrValue(t.AssignedTo),
		timePtrValue(t.DueDate),
		timePtrValue(t.CompletedAt),
	}
	for i, v := range values {
		out[i].value = v
	}
	return out
}

// diffTasks returns the field-level changes between old and new. A nil old
// task means creation (every non-empty field is reported as a change from nil);
// a nil new task means deletion (every non-empty field changes to nil).
func diffTasks(oldTask, newTask *models.Task) []models.FieldChange {
	oldFields := auditedFields(oldTask)
	newFields := auditedFields(newTask)
	changes := []models.FieldChange{}
	for i := range oldFields {
		o, n := oldFields[i].value, newFields[i].value
		if oldTask != nil && newTask != nil {
			if reflect.DeepEqual(o, n) {
				continue
			}
		} else if isEmptyValue(o) && isEmptyValue(n) {
			continue
		}
		changes = append(changes, models.FieldChange{Field: oldFields[i].name, OldValue: o, NewValue: n})
	}
	return changes
}

// isEmptyValue reports nil values and empty tag lists (used for create/delete
// snapshots, where an unset field carries no information).
func isEmptyValue(v interface{}) bool {
	if v == nil || v == "" {
		return true
	}
	if s, ok := v.([]string); ok {
		return len(s) == 0
	}
	return false
}
