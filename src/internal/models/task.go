package models

import (
	"fmt"
	"time"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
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
	Title       string       `json:"title"`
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
	Title       string       `json:"title" validate:"required,title"`
	Description string       `json:"description" validate:"max=2000"`
	Priority    TaskPriority `json:"priority" validate:"omitempty,oneof=low medium high critical"`
	Tags        []string     `json:"tags" validate:"max=20,dive,tagformat"`
	AssignedTo  *string      `json:"assigned_to,omitempty" validate:"omitempty,max=100"`
	DueDate     *time.Time   `json:"due_date,omitempty" validate:"omitempty,duedate"`
}

// UpdateTaskRequest represents a request to update an existing task
type UpdateTaskRequest struct {
	Title       *string       `json:"title,omitempty" validate:"omitempty,title"`
	Description *string       `json:"description,omitempty" validate:"omitempty,max=2000"`
	Status      *TaskStatus   `json:"status,omitempty" validate:"omitempty,oneof=pending in_progress completed cancelled on_hold"`
	Priority    *TaskPriority `json:"priority,omitempty" validate:"omitempty,oneof=low medium high critical"`
	Tags        []string      `json:"tags,omitempty" validate:"max=20,dive,tagformat"`
	AssignedTo  *string       `json:"assigned_to,omitempty" validate:"omitempty,max=100"`
	DueDate     *time.Time    `json:"due_date,omitempty" validate:"omitempty,duedate"`
}

// UpdateTaskStatusRequest represents a request to update task status
type UpdateTaskStatusRequest struct {
	Status TaskStatus `json:"status" validate:"required,oneof=pending in_progress completed cancelled on_hold"`
}

// SearchTasksQuery represents query parameters for searching tasks
type SearchTasksQuery struct {
	Query    string `form:"q" validate:"required,notblank,max=200"`
	PageSize int    `form:"page_size,default=20" validate:"min=1,max=100"`
}

// SearchTasksResponse represents the response for searching tasks
type SearchTasksResponse struct {
	Tasks      []Task `json:"tasks"`
	TotalCount int    `json:"total_count"`
	Query      string `json:"query"`
}

// ListTasksQuery represents query parameters for listing tasks
type ListTasksQuery struct {
	PageSize   int        `form:"page_size,default=20" validate:"min=1,max=100"`
	PageToken  string     `form:"page_token" validate:"omitempty,pagetoken"`
	Status     TaskStatus `form:"status" validate:"omitempty,oneof=pending in_progress completed cancelled on_hold"`
	AssignedTo string     `form:"assigned_to" validate:"max=100"`
	Tags       string     `form:"tags" validate:"omitempty,taglist,max=500"`
	SortOrder  SortOrder  `form:"sort_order" validate:"omitempty,oneof=created_at_asc created_at_desc due_date_asc due_date_desc priority_asc priority_desc"`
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
	Code    string                 `json:"code"`
	Message string                 `json:"message"`
	Details []apperrors.FieldError `json:"details"`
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

// IsValid reports whether the sort order is a known value.
func (o SortOrder) IsValid() bool {
	switch o {
	case SortOrderCreatedAtAsc, SortOrderCreatedAtDesc, SortOrderDueDateAsc,
		SortOrderDueDateDesc, SortOrderPriorityAsc, SortOrderPriorityDesc:
		return true
	default:
		return false
	}
}

// ParseTaskStatus converts a string to a TaskStatus, returning an
// apperrors.ValidationError for unknown values.
func ParseTaskStatus(s string) (TaskStatus, error) {
	v := TaskStatus(s)
	if !v.IsValid() {
		return "", apperrors.NewFieldValidationError("status", fmt.Sprintf("invalid status: %s", s))
	}
	return v, nil
}

// ParseTaskPriority converts a string to a TaskPriority, returning an
// apperrors.ValidationError for unknown values.
func ParseTaskPriority(s string) (TaskPriority, error) {
	v := TaskPriority(s)
	if !v.IsValid() {
		return "", apperrors.NewFieldValidationError("priority", fmt.Sprintf("invalid priority: %s", s))
	}
	return v, nil
}

// ParseSortOrder converts a string to a SortOrder, returning an
// apperrors.ValidationError for unknown values.
func ParseSortOrder(s string) (SortOrder, error) {
	v := SortOrder(s)
	if !v.IsValid() {
		return "", apperrors.NewFieldValidationError("sort_order", fmt.Sprintf("invalid sort_order: %s", s))
	}
	return v, nil
}

// NewErrorResponse builds the uniform error envelope. details is never nil so
// it always serializes as a JSON array.
func NewErrorResponse(code, message string, details []apperrors.FieldError) ErrorResponse {
	if details == nil {
		details = []apperrors.FieldError{}
	}
	return ErrorResponse{Error: ErrorDetail{Code: code, Message: message, Details: details}}
}
