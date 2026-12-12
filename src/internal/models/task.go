package models

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Validation limits shared by models, handlers and tests.
const (
	MinTitleLength       = 1
	MaxTitleLength       = 200
	MaxDescriptionLength = 5000
	MaxTags              = 20
	MaxTagLength         = 50
	MinPageSize          = 1
	MaxPageSize          = 100
	DefaultPageSize      = 20
)

// FieldError describes a validation failure for a single request field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationErrors is a collection of field-level validation failures.
type ValidationErrors []FieldError

// Error implements the error interface.
func (v ValidationErrors) Error() string {
	parts := make([]string, 0, len(v))
	for _, fe := range v {
		parts = append(parts, fe.Field+": "+fe.Message)
	}
	return strings.Join(parts, "; ")
}

// OrNil returns nil when there are no errors, otherwise the errors themselves.
func (v ValidationErrors) OrNil() error {
	if len(v) == 0 {
		return nil
	}
	return v
}

func (v *ValidationErrors) add(field, format string, args ...interface{}) {
	*v = append(*v, FieldError{Field: field, Message: fmt.Sprintf(format, args...)})
}

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }

func validateTitle(errs *ValidationErrors, field, title string) {
	switch {
	case isBlank(title):
		errs.add(field, "must not be blank")
	case utf8.RuneCountInString(title) < MinTitleLength || utf8.RuneCountInString(title) > MaxTitleLength:
		errs.add(field, "must be between %d and %d characters", MinTitleLength, MaxTitleLength)
	}
}

func validateDescription(errs *ValidationErrors, desc string) {
	if utf8.RuneCountInString(desc) > MaxDescriptionLength {
		errs.add("description", "must be at most %d characters", MaxDescriptionLength)
	}
}

func validateTags(errs *ValidationErrors, tags []string) {
	if len(tags) > MaxTags {
		errs.add("tags", "must contain at most %d tags", MaxTags)
	}
	for i, t := range tags {
		field := fmt.Sprintf("tags[%d]", i)
		if isBlank(t) {
			errs.add(field, "must not be blank")
		} else if utf8.RuneCountInString(t) > MaxTagLength {
			errs.add(field, "must be at most %d characters", MaxTagLength)
		}
	}
}

func validateDueDate(errs *ValidationErrors, d *time.Time) {
	if d != nil && d.IsZero() {
		errs.add("due_date", "must be a valid date")
	}
}

func validatePageSize(errs *ValidationErrors, n int) {
	if n < MinPageSize || n > MaxPageSize {
		errs.add("page_size", "must be between %d and %d", MinPageSize, MaxPageSize)
	}
}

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
	Query    string `form:"q" binding:"required,min=1"`
	PageSize int    `form:"page_size,default=20" binding:"min=1,max=100"`
}

// SearchTasksResponse represents the response for searching tasks
type SearchTasksResponse struct {
	Tasks      []Task `json:"tasks"`
	TotalCount int    `json:"total_count"`
	Query      string `json:"query"`
}

// ListTasksQuery represents query parameters for listing tasks
type ListTasksQuery struct {
	PageSize   int        `form:"page_size,default=20" binding:"min=1,max=100"`
	PageToken  string     `form:"page_token"`
	Status     TaskStatus `form:"status"`
	AssignedTo string     `form:"assigned_to"`
	Tags       string     `form:"tags"`
	SortOrder  SortOrder  `form:"sort_order"`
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

// Validate checks the create request. An empty priority is allowed and means the default.
func (r CreateTaskRequest) Validate() error {
	var errs ValidationErrors
	validateTitle(&errs, "title", r.Title)
	validateDescription(&errs, r.Description)
	if r.Priority != "" && !r.Priority.IsValid() {
		errs.add("priority", "must be one of: low, medium, high, critical")
	}
	validateTags(&errs, r.Tags)
	validateDueDate(&errs, r.DueDate)
	return errs.OrNil()
}

// Validate checks the update request; only provided fields are validated.
func (r UpdateTaskRequest) Validate() error {
	var errs ValidationErrors
	if r.Title != nil {
		validateTitle(&errs, "title", *r.Title)
	}
	if r.Description != nil {
		validateDescription(&errs, *r.Description)
	}
	if r.Status != nil && !r.Status.IsValid() {
		errs.add("status", "must be one of: pending, in_progress, completed, cancelled, on_hold")
	}
	if r.Priority != nil && !r.Priority.IsValid() {
		errs.add("priority", "must be one of: low, medium, high, critical")
	}
	validateTags(&errs, r.Tags)
	validateDueDate(&errs, r.DueDate)
	return errs.OrNil()
}

// Validate checks the status update request.
func (r UpdateTaskStatusRequest) Validate() error {
	var errs ValidationErrors
	if r.Status == "" {
		errs.add("status", "is required")
	} else if !r.Status.IsValid() {
		errs.add("status", "must be one of: pending, in_progress, completed, cancelled, on_hold")
	}
	return errs.OrNil()
}

// Validate checks the list query. Empty status and sort_order mean "no filter"/default.
func (q ListTasksQuery) Validate() error {
	var errs ValidationErrors
	validatePageSize(&errs, q.PageSize)
	if q.Status != "" && !q.Status.IsValid() {
		errs.add("status", "must be one of: pending, in_progress, completed, cancelled, on_hold")
	}
	if q.SortOrder != "" && !q.SortOrder.IsValid() {
		errs.add("sort_order", "must be one of: created_at_asc, created_at_desc, due_date_asc, due_date_desc, priority_asc, priority_desc")
	}
	return errs.OrNil()
}

// Validate checks the search query.
func (q SearchTasksQuery) Validate() error {
	var errs ValidationErrors
	if isBlank(q.Query) {
		errs.add("q", "must not be blank")
	}
	validatePageSize(&errs, q.PageSize)
	return errs.OrNil()
}
