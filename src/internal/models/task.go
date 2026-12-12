package models

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// TaskStatus represents the current state of a task
type TaskStatus string

const (
	TaskStatusPending    TaskStatus = "pending"
	TaskStatusInProgress TaskStatus = "in_progress"
	TaskStatusCompleted  TaskStatus = "completed"
	TaskStatusCancelled  TaskStatus = "cancelled"
	TaskStatusOnHold     TaskStatus = "on_hold"
)

// TaskPriority represents the priority level of a task
type TaskPriority string

const (
	TaskPriorityLow      TaskPriority = "low"
	TaskPriorityMedium   TaskPriority = "medium"
	TaskPriorityHigh     TaskPriority = "high"
	TaskPriorityCritical TaskPriority = "critical"
)

// SortOrder represents the sort order for task listing
type SortOrder string

const (
	SortOrderCreatedAtAsc  SortOrder = "created_at_asc"
	SortOrderCreatedAtDesc SortOrder = "created_at_desc"
	SortOrderDueDateAsc    SortOrder = "due_date_asc"
	SortOrderDueDateDesc   SortOrder = "due_date_desc"
	SortOrderPriorityAsc   SortOrder = "priority_asc"
	SortOrderPriorityDesc  SortOrder = "priority_desc"
)

// Task represents a task in the system
type Task struct {
	ID          string       `json:"id"`
	Title       string       `json:"title" binding:"required,min=1,max=200"`
	Description string       `json:"description"`
	Status      TaskStatus   `json:"status"`
	Priority    TaskPriority `json:"priority"`
	Tags        []string     `json:"tags"`
	CreatedBy   string       `json:"created_by"`
	AssignedTo  *string      `json:"assigned_to,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
	DueDate     *time.Time   `json:"due_date,omitempty"`
	CompletedAt *time.Time   `json:"completed_at,omitempty"`
}

// CreateTaskRequest represents a request to create a new task
type CreateTaskRequest struct {
	Title       string       `json:"title" binding:"required,min=1,max=200"`
	Description string       `json:"description"`
	Priority    TaskPriority `json:"priority"`
	Tags        []string     `json:"tags"`
	AssignedTo  *string      `json:"assigned_to,omitempty"`
	DueDate     *time.Time   `json:"due_date,omitempty"`
}

// UpdateTaskRequest represents a request to update an existing task
type UpdateTaskRequest struct {
	Title       *string       `json:"title,omitempty" binding:"omitempty,min=1,max=200"`
	Description *string       `json:"description,omitempty"`
	Status      *TaskStatus   `json:"status,omitempty"`
	Priority    *TaskPriority `json:"priority,omitempty"`
	Tags        []string      `json:"tags,omitempty"`
	AssignedTo  *string       `json:"assigned_to,omitempty"`
	DueDate     *time.Time    `json:"due_date,omitempty"`
}

// UpdateTaskStatusRequest represents a request to update task status
type UpdateTaskStatusRequest struct {
	Status TaskStatus `json:"status" binding:"required"`
}

// SearchTasksQuery represents query parameters for searching tasks
type SearchTasksQuery struct {
	Query     string `form:"q" binding:"required,min=1"`
	PageSize  int    `form:"page_size,default=20" binding:"min=1,max=100"`
	PageToken string `form:"page_token"`
}

// SearchTasksResponse represents the response for searching tasks
type SearchTasksResponse struct {
	Tasks      []Task `json:"tasks"`
	TotalCount int    `json:"total_count"`
	Query      string `json:"query"`
	// NextPageToken is an opaque keyset cursor; omitted on the last page.
	NextPageToken string `json:"next_page_token,omitempty"`
}

// ListTasksQuery represents query parameters for listing tasks.
//
// Status and Priority accept a comma-separated list of values (e.g.
// "status=pending,on_hold"); a task matches if it has any of them. Date
// filters accept RFC 3339 timestamps or YYYY-MM-DD and are inclusive. Call
// Validate to parse and check the filters.
type ListTasksQuery struct {
	PageSize      int        `form:"page_size,default=20" binding:"min=1,max=100"`
	PageToken     string     `form:"page_token"`
	Status        TaskStatus `form:"status"`
	Priority      string     `form:"priority"`
	AssignedTo    string     `form:"assigned_to"`
	CreatedBy     string     `form:"created_by"`
	Tags          string     `form:"tags"`
	DueAfter      string     `form:"due_after"`
	DueBefore     string     `form:"due_before"`
	CreatedAfter  string     `form:"created_after"`
	CreatedBefore string     `form:"created_before"`
	SortOrder     SortOrder  `form:"sort_order"`
}

// ValidationError describes invalid client input; handlers map it to
// 400 VALIDATION_ERROR.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// ValidationErrorf builds a *ValidationError from a format string.
func ValidationErrorf(format string, args ...interface{}) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

// TaskFilters is the validated, parsed form of the filter fields of a
// ListTasksQuery. Zero values mean "no constraint".
type TaskFilters struct {
	Statuses      []TaskStatus
	Priorities    []TaskPriority
	AssignedTo    string
	CreatedBy     string
	Tags          []string
	DueAfter      *time.Time
	DueBefore     *time.Time
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
}

// Validate parses and validates the filter fields. Enum values are checked with
// IsValid(); malformed dates and inverted ranges are rejected with a
// *ValidationError.
func (q ListTasksQuery) Validate() (*TaskFilters, error) {
	f := &TaskFilters{AssignedTo: q.AssignedTo, CreatedBy: q.CreatedBy}

	var err error
	if f.Statuses, err = ParseEnumList("status", string(q.Status), func(v TaskStatus) bool { return v.IsValid() }); err != nil {
		return nil, err
	}
	if f.Priorities, err = ParseEnumList("priority", q.Priority, func(v TaskPriority) bool { return v.IsValid() }); err != nil {
		return nil, err
	}
	// Blank entries are kept (and must match) to preserve origin semantics:
	// "go," requires a task tagged both "go" and "".
	if q.Tags != "" {
		for _, tag := range strings.Split(q.Tags, ",") {
			f.Tags = append(f.Tags, strings.TrimSpace(tag))
		}
	}

	for _, tf := range []struct {
		name     string
		raw      string
		endOfDay bool
		dst      **time.Time
	}{
		{"due_after", q.DueAfter, false, &f.DueAfter},
		{"due_before", q.DueBefore, true, &f.DueBefore},
		{"created_after", q.CreatedAfter, false, &f.CreatedAfter},
		{"created_before", q.CreatedBefore, true, &f.CreatedBefore},
	} {
		if *tf.dst, err = ParseFilterTime(tf.name, tf.raw, tf.endOfDay); err != nil {
			return nil, err
		}
	}
	if f.DueAfter != nil && f.DueBefore != nil && f.DueAfter.After(*f.DueBefore) {
		return nil, ValidationErrorf("due_after must not be later than due_before")
	}
	if f.CreatedAfter != nil && f.CreatedBefore != nil && f.CreatedAfter.After(*f.CreatedBefore) {
		return nil, ValidationErrorf("created_after must not be later than created_before")
	}
	return f, nil
}

// SplitList splits a comma-separated value, trimming blanks and dropping empties.
func SplitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// ParseEnumList splits a comma-separated value into enum values, rejecting any
// value for which valid returns false.
func ParseEnumList[T ~string](name, raw string, valid func(T) bool) ([]T, error) {
	var out []T
	for _, v := range SplitList(raw) {
		e := T(v)
		if !valid(e) {
			return nil, ValidationErrorf("invalid %s: %s", name, v)
		}
		out = append(out, e)
	}
	return out, nil
}

// ParseFilterTime parses an RFC 3339 timestamp or a YYYY-MM-DD date. When
// endOfDay is true a date-only value resolves to the last instant of that day,
// so an inclusive upper bound covers the whole named day.
func ParseFilterTime(name, v string, endOfDay bool) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return &t, nil
	}
	if t, err := time.Parse("2006-01-02", v); err == nil {
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		return &t, nil
	}
	return nil, ValidationErrorf("invalid %s: %q (expected RFC 3339 or YYYY-MM-DD)", name, v)
}

// Matches reports whether a task satisfies every filter (AND across fields,
// OR within a multi-value field, all-of for tags).
func (f *TaskFilters) Matches(t *Task) bool {
	if len(f.Statuses) > 0 && !slices.Contains(f.Statuses, t.Status) {
		return false
	}
	if len(f.Priorities) > 0 && !slices.Contains(f.Priorities, t.Priority) {
		return false
	}
	if f.AssignedTo != "" && (t.AssignedTo == nil || *t.AssignedTo != f.AssignedTo) {
		return false
	}
	if f.CreatedBy != "" && t.CreatedBy != f.CreatedBy {
		return false
	}
	for _, tag := range f.Tags {
		found := false
		for _, tt := range t.Tags {
			if tt == tag {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if f.DueAfter != nil || f.DueBefore != nil {
		if t.DueDate == nil {
			return false
		}
		if f.DueAfter != nil && t.DueDate.Before(*f.DueAfter) {
			return false
		}
		if f.DueBefore != nil && t.DueDate.After(*f.DueBefore) {
			return false
		}
	}
	if f.CreatedAfter != nil && t.CreatedAt.Before(*f.CreatedAfter) {
		return false
	}
	if f.CreatedBefore != nil && t.CreatedAt.After(*f.CreatedBefore) {
		return false
	}
	return true
}

// ListTasksResponse represents the response for listing tasks
type ListTasksResponse struct {
	Tasks         []Task `json:"tasks"`
	NextPageToken string `json:"next_page_token,omitempty"`
	TotalCount    int    `json:"total_count"`
}

// TaskStats represents aggregate counts of tasks
type TaskStats struct {
	Total      int                  `json:"total"`
	ByStatus   map[TaskStatus]int   `json:"by_status"`
	ByPriority map[TaskPriority]int `json:"by_priority"`
}

// ErrorResponse represents an error response
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail contains error details
type ErrorDetail struct {
	Code    string      `json:"code"`
	Message string      `json:"message"`
	Details interface{} `json:"details,omitempty"`
}

// Validate validates the task status
func (s TaskStatus) IsValid() bool {
	switch s {
	case TaskStatusPending, TaskStatusInProgress, TaskStatusCompleted,
		TaskStatusCancelled, TaskStatusOnHold:
		return true
	default:
		return false
	}
}

// Validate validates the task priority
func (p TaskPriority) IsValid() bool {
	switch p {
	case TaskPriorityLow, TaskPriorityMedium, TaskPriorityHigh, TaskPriorityCritical:
		return true
	default:
		return false
	}
}

// GetPriorityValue returns a numeric value for priority sorting
func (p TaskPriority) GetValue() int {
	switch p {
	case TaskPriorityLow:
		return 1
	case TaskPriorityMedium:
		return 2
	case TaskPriorityHigh:
		return 3
	case TaskPriorityCritical:
		return 4
	default:
		return 2
	}
}
