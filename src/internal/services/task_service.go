package services

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/google/uuid"
)

// TaskService provides task management operations
type TaskService struct {
	mu    sync.RWMutex
	tasks map[string]*models.Task
	// audit records every mutation. It is called while mu is held (lock order:
	// TaskService.mu, then AuditService.mu). May be nil, which disables auditing.
	audit *AuditService
}

// NewTaskService creates a new task service instance that records mutations
// in the given audit service.
func NewTaskService(audit *AuditService) *TaskService {
	s := &TaskService{
		tasks: make(map[string]*models.Task),
		audit: audit,
	}
	s.initializeSampleData()
	return s
}

// initializeSampleData creates some sample tasks
func (s *TaskService) initializeSampleData() {
	ctx := context.Background()
	sampleTasks := []models.CreateTaskRequest{
		{
			Title:       "Implement Go REST API",
			Description: "Create REST API with Gin framework",
			Priority:    models.TaskPriorityHigh,
			Tags:        []string{"go", "rest", "api"},
		},
		{
			Title:       "Add gRPC support",
			Description: "Implement gRPC server with native Go support",
			Priority:    models.TaskPriorityMedium,
			Tags:        []string{"go", "grpc", "protobuf"},
		},
	}

	for _, req := range sampleTasks {
		if _, err := s.CreateTask(ctx, req); err != nil {
			logging.FromContext(ctx).Error("failed to create sample task", "error", err)
		}
	}
}

// recordAudit appends an audit entry; callers must hold s.mu.
func (s *TaskService) recordAudit(ctx context.Context, taskID string, action models.AuditAction, changes []models.FieldChange) {
	if s.audit == nil {
		return
	}
	s.audit.Append(ctx, taskID, action, changes)
}

// taskNotFound logs the miss and returns the standard not-found error.
func taskNotFound(ctx context.Context, id string) error {
	logging.FromContext(ctx).Warn("task not found", "task_id", id)
	return fmt.Errorf("task with ID %s not found", id)
}

// GetTask retrieves a task by ID
func (s *TaskService) GetTask(ctx context.Context, id string) (*models.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	task, exists := s.tasks[id]
	if !exists {
		return nil, taskNotFound(ctx, id)
	}

	logging.FromContext(ctx).Debug("task retrieved", "task_id", id)
	return task, nil
}

// CreateTask creates a new task
func (s *TaskService) CreateTask(ctx context.Context, req models.CreateTaskRequest) (*models.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	task := &models.Task{
		ID:          uuid.New().String(),
		Title:       req.Title,
		Description: req.Description,
		Status:      models.TaskStatusPending,
		Priority:    req.Priority,
		Tags:        req.Tags,
		CreatedBy:   "system",
		AssignedTo:  req.AssignedTo,
		CreatedAt:   now,
		UpdatedAt:   now,
		DueDate:     req.DueDate,
	}

	// Set default priority if not specified
	if task.Priority == "" {
		task.Priority = models.TaskPriorityMedium
	}

	// Validate priority
	if !task.Priority.IsValid() {
		logging.FromContext(ctx).Warn("task creation rejected: invalid priority", "priority", string(task.Priority))
		return nil, fmt.Errorf("invalid priority: %s", task.Priority)
	}

	// Initialize empty tags slice if nil
	if task.Tags == nil {
		task.Tags = []string{}
	}

	s.tasks[task.ID] = task
	s.recordAudit(ctx, task.ID, models.AuditActionCreated, diffTasks(nil, task))
	logging.FromContext(ctx).Info("task created",
		"task_id", task.ID,
		"priority", string(task.Priority),
	)
	return task, nil
}

// UpdateTask updates an existing task
func (s *TaskService) UpdateTask(ctx context.Context, id string, req models.UpdateTaskRequest) (*models.Task, error) {
	return s.updateTask(ctx, id, req, models.AuditActionUpdated)
}

// updateTask applies req and records an audit entry with the given action when
// at least one audited field changed.
func (s *TaskService) updateTask(ctx context.Context, id string, req models.UpdateTaskRequest, action models.AuditAction) (*models.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, exists := s.tasks[id]
	if !exists {
		return nil, taskNotFound(ctx, id)
	}

	// Validate before mutating so a rejected update leaves the task untouched.
	if req.Status != nil && !req.Status.IsValid() {
		logging.FromContext(ctx).Warn("task update rejected: invalid status", "task_id", id, "status", string(*req.Status))
		return nil, fmt.Errorf("invalid status: %s", *req.Status)
	}
	if req.Priority != nil && !req.Priority.IsValid() {
		logging.FromContext(ctx).Warn("task update rejected: invalid priority", "task_id", id, "priority", string(*req.Priority))
		return nil, fmt.Errorf("invalid priority: %s", *req.Priority)
	}

	before := auditSnapshot(task)

	// Update fields if provided
	if req.Title != nil {
		task.Title = *req.Title
	}
	if req.Description != nil {
		task.Description = *req.Description
	}
	if req.Status != nil {
		task.Status = *req.Status

		// Set completed time if status changes to completed
		if task.Status == models.TaskStatusCompleted && task.CompletedAt == nil {
			now := time.Now()
			task.CompletedAt = &now
		}
	}
	if req.Priority != nil {
		task.Priority = *req.Priority
	}
	if req.Tags != nil {
		task.Tags = req.Tags
	}
	if req.AssignedTo != nil {
		task.AssignedTo = req.AssignedTo
	}
	if req.DueDate != nil {
		task.DueDate = req.DueDate
	}

	task.UpdatedAt = time.Now()
	if changes := diffTasks(before, task); len(changes) > 0 {
		s.recordAudit(ctx, id, action, changes)
	}
	logging.FromContext(ctx).Info("task updated", "task_id", id)
	return task, nil
}

// auditSnapshot returns a deep-enough copy of task for later diffing.
func auditSnapshot(task *models.Task) *models.Task {
	c := *task
	c.Tags = append([]string(nil), task.Tags...)
	return &c
}

// UpdateTaskStatus updates the status of a task
func (s *TaskService) UpdateTaskStatus(ctx context.Context, id string, status models.TaskStatus) (*models.Task, error) {
	task, err := s.updateTask(ctx, id, models.UpdateTaskRequest{
		Status: &status,
	}, models.AuditActionStatusChanged)
	if err != nil {
		return nil, err
	}
	logging.FromContext(ctx).Info("task status changed", "task_id", id, "status", string(status))
	return task, nil
}

// GetStats returns aggregate counts of tasks grouped by status and priority.
// All known status and priority keys are present in the response (zero-initialized
// when empty) so consumers can rely on a stable shape.
func (s *TaskService) GetStats(ctx context.Context) *models.TaskStats {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stats := &models.TaskStats{
		Total: len(s.tasks),
		ByStatus: map[models.TaskStatus]int{
			models.TaskStatusPending:    0,
			models.TaskStatusInProgress: 0,
			models.TaskStatusCompleted:  0,
			models.TaskStatusCancelled:  0,
			models.TaskStatusOnHold:     0,
		},
		ByPriority: map[models.TaskPriority]int{
			models.TaskPriorityLow:      0,
			models.TaskPriorityMedium:   0,
			models.TaskPriorityHigh:     0,
			models.TaskPriorityCritical: 0,
		},
	}

	for _, task := range s.tasks {
		stats.ByStatus[task.Status]++
		stats.ByPriority[task.Priority]++
	}

	logging.FromContext(ctx).Debug("task stats computed", "total", stats.Total)

	return stats
}

// DeleteTask deletes a task by ID
func (s *TaskService) DeleteTask(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, exists := s.tasks[id]
	if !exists {
		return taskNotFound(ctx, id)
	}

	delete(s.tasks, id)
	s.recordAudit(ctx, id, models.AuditActionDeleted, diffTasks(task, nil))
	logging.FromContext(ctx).Info("task deleted", "task_id", id)
	return nil
}
