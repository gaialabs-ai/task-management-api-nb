// Package audit records an append-only trail of every task mutation and
// serves it back with keyset pagination and filters.
//
// Events are written by the task service while it holds its own lock, so the
// trail can never disagree with the task state. Events outlive the tasks they
// describe: the history of a deleted task stays readable.
//
// The in-memory store is unbounded by design; the AuditStore interface keeps a
// persistent implementation open.
package audit

import "time"

// Action is the kind of mutation an event records.
type Action string

const (
	ActionTaskCreated       Action = "task.created"
	ActionTaskUpdated       Action = "task.updated"
	ActionTaskStatusChanged Action = "task.status_changed"
	ActionTaskDeleted       Action = "task.deleted"
)

// IsValid reports whether a is a known action.
func (a Action) IsValid() bool {
	switch a {
	case ActionTaskCreated, ActionTaskUpdated, ActionTaskStatusChanged, ActionTaskDeleted:
		return true
	default:
		return false
	}
}

// DefaultActor is recorded when a request carries no (valid) X-Actor header.
const DefaultActor = "anonymous"

// Change is one field-level difference. Old is nil when the field did not
// exist before (create); New is nil when it no longer exists (delete) or was
// cleared. Values are JSON-serialisable (strings, string slices, timestamps).
type Change struct {
	Field string `json:"field"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

// Event is one immutable audit record.
//
// Task descriptions (and every other task field) are stored verbatim in
// Changes: the audit trail is the system of record for what changed. Only
// application logs omit descriptions.
type Event struct {
	ID string `json:"id"`
	// Sequence is the 1-based position in the global append order.
	Sequence  int64     `json:"sequence"`
	TaskID    string    `json:"task_id"`
	Action    Action    `json:"action"`
	Actor     string    `json:"actor"`
	Timestamp time.Time `json:"timestamp"`
	RequestID string    `json:"request_id,omitempty"`
	Changes   []Change  `json:"changes"`
}

// Filter narrows a listing. Zero values mean "no constraint"; After and Before
// are inclusive bounds on Timestamp.
type Filter struct {
	TaskID  string
	Actions []Action
	Actor   string
	After   *time.Time
	Before  *time.Time
}

// Matches reports whether e satisfies every constraint of f.
func (f Filter) Matches(e Event) bool {
	if f.TaskID != "" && e.TaskID != f.TaskID {
		return false
	}
	if len(f.Actions) > 0 {
		found := false
		for _, a := range f.Actions {
			if a == e.Action {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if f.Actor != "" && e.Actor != f.Actor {
		return false
	}
	if f.After != nil && e.Timestamp.Before(*f.After) {
		return false
	}
	if f.Before != nil && e.Timestamp.After(*f.Before) {
		return false
	}
	return true
}

// ListResponse is one page of events, oldest first.
type ListResponse struct {
	Events        []Event `json:"events"`
	NextPageToken string  `json:"next_page_token,omitempty"`
	TotalCount    int     `json:"total_count"`
}
