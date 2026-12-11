package models

import (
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
	SortOrderTitleAsc      SortOrder = "title_asc"
	SortOrderTitleDesc     SortOrder = "title_desc"
	SortOrderUpdatedAtAsc  SortOrder = "updated_at_asc"
	SortOrderUpdatedAtDesc SortOrder = "updated_at_desc"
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
	Priority    TaskPriority `json:"priority" binding:"omitempty,task_priority"`
	Tags        []string     `json:"tags"`
	AssignedTo  *string      `json:"assigned_to,omitempty"`
	DueDate     *time.Time   `json:"due_date,omitempty"`
}

// UpdateTaskRequest represents a request to update an existing task
type UpdateTaskRequest struct {
	Title       *string       `json:"title,omitempty" binding:"omitempty,min=1,max=200"`
	Description *string       `json:"description,omitempty"`
	Status      *TaskStatus   `json:"status,omitempty" binding:"omitempty,task_status"`
	Priority    *TaskPriority `json:"priority,omitempty" binding:"omitempty,task_priority"`
	Tags        []string      `json:"tags,omitempty"`
	AssignedTo  *string       `json:"assigned_to,omitempty"`
	DueDate     *time.Time    `json:"due_date,omitempty"`
}

// UpdateTaskStatusRequest represents a request to update task status
type UpdateTaskStatusRequest struct {
	Status TaskStatus `json:"status" binding:"required,task_status"`
}

// SearchTasksQuery represents query parameters for searching tasks
type SearchTasksQuery struct {
	Query     string `form:"q" binding:"required,min=1"`
	PageSize  int    `form:"page_size,default=20" binding:"min=1,max=100"`
	PageToken string `form:"page_token"`

	// Offset is the decoded PageToken; set by the handler, never bound.
	Offset int `form:"-"`
}

// SearchTasksResponse represents the response for searching tasks
type SearchTasksResponse struct {
	Tasks         []Task `json:"tasks"`
	NextPageToken string `json:"next_page_token,omitempty"`
	TotalCount    int    `json:"total_count"`
	Query         string `json:"query"`
}

// ListTasksQuery represents query parameters for listing tasks
type ListTasksQuery struct {
	PageSize   int        `form:"page_size,default=20" binding:"min=1,max=100"`
	PageToken  string     `form:"page_token"`
	Status     TaskStatus `form:"status" binding:"omitempty,task_status"`
	AssignedTo string     `form:"assigned_to"`
	Tags       string     `form:"tags"`
	SortOrder  SortOrder  `form:"sort_order" binding:"omitempty,sort_order"`

	// Offset is the decoded PageToken; set by the handler, never bound.
	Offset int `form:"-"`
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

// IsValid reports whether the sort order is a known value
func (o SortOrder) IsValid() bool {
	switch o {
	case SortOrderCreatedAtAsc, SortOrderCreatedAtDesc,
		SortOrderDueDateAsc, SortOrderDueDateDesc,
		SortOrderPriorityAsc, SortOrderPriorityDesc,
		SortOrderTitleAsc, SortOrderTitleDesc,
		SortOrderUpdatedAtAsc, SortOrderUpdatedAtDesc:
		return true
	default:
		return false
	}
}
