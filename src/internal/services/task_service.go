package services

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
	"github.com/google/uuid"
)

// TaskService provides task management operations
type TaskService struct {
	mu    sync.RWMutex
	tasks map[string]*models.Task
	audit audit.AuditStore
}

// NewTaskService creates a new task service instance. Unless WithAuditStore is
// given it records audit events in a new in-memory store. Sample data is
// seeded before the store is attached, so the trail starts empty.
func NewTaskService(opts ...Option) *TaskService {
	s := &TaskService{
		tasks: make(map[string]*models.Task),
	}
	s.initializeSampleData()
	s.audit = audit.NewMemoryStore()
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// initializeSampleData creates some sample tasks
func (s *TaskService) initializeSampleData() {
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
		s.CreateTask(context.Background(), req)
	}
}

// listSpec returns the keyset ordering for a sort order. The default order is
// created_at ascending; created_at is immutable so cursors stay stable while
// tasks are mutated. Every ordering ends with an id tie-break.
func listSpec(order models.SortOrder) pagination.Spec[*models.Task] {
	id := func(t *models.Task) string { return t.ID }
	createdKey := func(t *models.Task) int64 { return t.CreatedAt.UnixNano() }
	// Tasks without a due date sort last in both directions.
	dueKey := func(missing int64) func(*models.Task) int64 {
		return func(t *models.Task) int64 {
			if t.DueDate == nil {
				return missing
			}
			return t.DueDate.UnixNano()
		}
	}
	prioKey := func(t *models.Task) int64 { return int64(t.Priority.GetValue()) }

	switch order {
	case models.SortOrderCreatedAtDesc:
		return pagination.Spec[*models.Task]{Name: string(order), Key: createdKey, ID: id, Desc: true}
	case models.SortOrderDueDateAsc:
		return pagination.Spec[*models.Task]{Name: string(order), Key: dueKey(math.MaxInt64), ID: id}
	case models.SortOrderDueDateDesc:
		return pagination.Spec[*models.Task]{Name: string(order), Key: dueKey(math.MinInt64), ID: id, Desc: true}
	case models.SortOrderPriorityAsc:
		return pagination.Spec[*models.Task]{Name: string(order), Key: prioKey, ID: id}
	case models.SortOrderPriorityDesc:
		return pagination.Spec[*models.Task]{Name: string(order), Key: prioKey, ID: id, Desc: true}
	default: // created_at_asc, "" and unknown values
		return pagination.Spec[*models.Task]{Name: string(models.SortOrderCreatedAtAsc), Key: createdKey, ID: id}
	}
}

// ListTasks returns a keyset-paginated list of tasks with optional filters.
// Invalid filters return *models.ValidationError and invalid page tokens wrap
// pagination.ErrInvalidToken.
func (s *TaskService) ListTasks(ctx context.Context, query models.ListTasksQuery) (*models.ListTasksResponse, error) {
	filters, err := query.Validate()
	if err != nil {
		logging.FromContext(ctx).Info("task list rejected", slog.String("reason", "invalid_filter"))
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	tasks := make([]*models.Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		if filters.Matches(task) {
			tasks = append(tasks, task)
		}
	}

	page, err := pagination.Paginate(tasks, listSpec(query.SortOrder), query.PageSize, query.PageToken)
	if err != nil {
		logging.FromContext(ctx).Info("task list rejected", slog.String("reason", "invalid_page_token"))
		return nil, err
	}

	var paginatedTasks []models.Task
	for _, task := range page.Items {
		paginatedTasks = append(paginatedTasks, *task)
	}

	logging.FromContext(ctx).Debug("tasks listed",
		slog.Int("total_count", page.TotalCount),
		slog.Int("returned", len(paginatedTasks)),
		slog.Int("page_size", pagination.ClampPageSize(query.PageSize)),
	)

	return &models.ListTasksResponse{
		Tasks:         paginatedTasks,
		NextPageToken: page.NextPageToken,
		TotalCount:    page.TotalCount,
	}, nil
}

// GetTask retrieves a task by ID
func (s *TaskService) GetTask(ctx context.Context, id string) (*models.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	task, exists := s.tasks[id]
	if !exists {
		logging.FromContext(ctx).Debug("task not found", slog.String("task_id", id))
		return nil, fmt.Errorf("task with ID %s not found", id)
	}

	logging.FromContext(ctx).Debug("task retrieved", slog.String("task_id", id))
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
		logging.FromContext(ctx).Info("task creation rejected", slog.String("reason", "invalid_priority"))
		return nil, fmt.Errorf("invalid priority: %s", task.Priority)
	}

	// Initialize empty tags slice if nil
	if task.Tags == nil {
		task.Tags = []string{}
	}

	if err := s.record(ctx, audit.ActionTaskCreated, task.ID, diffTasks(nil, task)); err != nil {
		logging.FromContext(ctx).Error("audit append failed", slog.String("task_id", task.ID), slog.String("error", err.Error()))
		return nil, fmt.Errorf("record audit event: %w", err)
	}

	s.tasks[task.ID] = task
	logging.FromContext(ctx).Info("task created",
		slog.String("task_id", task.ID),
		slog.String("priority", string(task.Priority)),
		slog.Int("tags_count", len(task.Tags)),
	)
	return task, nil
}

// UpdateTask updates an existing task and records one task.updated audit event.
func (s *TaskService) UpdateTask(ctx context.Context, id string, req models.UpdateTaskRequest) (*models.Task, error) {
	return s.applyUpdate(ctx, audit.ActionTaskUpdated, id, req)
}

// applyUpdate applies req to a copy of the task, appends the audit event and
// only then commits the copy, so a rejected update changes neither the task
// nor the trail. Callers pass the action to record.
func (s *TaskService) applyUpdate(ctx context.Context, action audit.Action, id string, req models.UpdateTaskRequest) (*models.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	log := logging.FromContext(ctx)
	task, exists := s.tasks[id]
	if !exists {
		log.Debug("task not found", slog.String("task_id", id))
		return nil, fmt.Errorf("task with ID %s not found", id)
	}

	updated := *task

	// Update fields if provided
	if req.Title != nil {
		updated.Title = *req.Title
	}
	if req.Description != nil {
		updated.Description = *req.Description
	}
	if req.Status != nil {
		if !req.Status.IsValid() {
			log.Info("task update rejected", slog.String("task_id", id), slog.String("reason", "invalid_status"))
			return nil, fmt.Errorf("invalid status: %s", *req.Status)
		}
		updated.Status = *req.Status

		// Set completed time if status changes to completed
		if updated.Status == models.TaskStatusCompleted && updated.CompletedAt == nil {
			now := time.Now()
			updated.CompletedAt = &now
		}
	}
	if req.Priority != nil {
		if !req.Priority.IsValid() {
			log.Info("task update rejected", slog.String("task_id", id), slog.String("reason", "invalid_priority"))
			return nil, fmt.Errorf("invalid priority: %s", *req.Priority)
		}
		updated.Priority = *req.Priority
	}
	if req.Tags != nil {
		updated.Tags = req.Tags
	}
	if req.AssignedTo != nil {
		updated.AssignedTo = req.AssignedTo
	}
	if req.DueDate != nil {
		updated.DueDate = req.DueDate
	}

	updated.UpdatedAt = time.Now()

	if err := s.record(ctx, action, id, diffTasks(task, &updated)); err != nil {
		log.Error("audit append failed", slog.String("task_id", id), slog.String("error", err.Error()))
		return nil, fmt.Errorf("record audit event: %w", err)
	}
	*task = updated

	log.Info("task updated",
		slog.String("task_id", id),
		slog.String("status", string(task.Status)),
		slog.String("priority", string(task.Priority)),
	)
	return task, nil
}

// UpdateTaskStatus updates the status of a task and records one
// task.status_changed audit event.
func (s *TaskService) UpdateTaskStatus(ctx context.Context, id string, status models.TaskStatus) (*models.Task, error) {
	return s.applyUpdate(ctx, audit.ActionTaskStatusChanged, id, models.UpdateTaskRequest{
		Status: &status,
	})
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

	logging.FromContext(ctx).Debug("task stats computed", slog.Int("total", stats.Total))

	return stats
}

// searchSpec orders matches by relevance score (descending) then id.
var searchSpec = pagination.Spec[scoredTask]{
	Name: "relevance",
	Key:  func(m scoredTask) int64 { return int64(m.score) },
	ID:   func(m scoredTask) string { return m.task.ID },
	Desc: true,
}

type scoredTask struct {
	task  *models.Task
	score int
}

// SearchTasks performs a case-insensitive full-text search across task titles,
// descriptions, and tags. Results are ordered by relevance (title matches
// first, then description, then tags) with an id tie-break and are paginated
// with opaque keyset cursors. An invalid page token wraps
// pagination.ErrInvalidToken.
func (s *TaskService) SearchTasks(ctx context.Context, query models.SearchTasksQuery) (*models.SearchTasksResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	q := strings.ToLower(query.Query)

	var matches []scoredTask
	for _, task := range s.tasks {
		score := 0
		if strings.Contains(strings.ToLower(task.Title), q) {
			score += 3
		}
		if strings.Contains(strings.ToLower(task.Description), q) {
			score += 2
		}
		for _, tag := range task.Tags {
			if strings.Contains(strings.ToLower(tag), q) {
				score += 1
				break
			}
		}
		if score > 0 {
			matches = append(matches, scoredTask{task: task, score: score})
		}
	}

	page, err := pagination.Paginate(matches, searchSpec, query.PageSize, query.PageToken)
	if err != nil {
		logging.FromContext(ctx).Info("task search rejected", slog.String("reason", "invalid_page_token"))
		return nil, err
	}

	tasks := make([]models.Task, 0, len(page.Items))
	for _, m := range page.Items {
		tasks = append(tasks, *m.task)
	}

	// The search text itself is intentionally not logged.
	logging.FromContext(ctx).Debug("tasks searched",
		slog.Int("matches", page.TotalCount),
		slog.Int("returned", len(tasks)),
	)

	return &models.SearchTasksResponse{
		Tasks:         tasks,
		TotalCount:    page.TotalCount,
		Query:         query.Query,
		NextPageToken: page.NextPageToken,
	}, nil
}

// DeleteTask deletes a task by ID
func (s *TaskService) DeleteTask(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, exists := s.tasks[id]
	if !exists {
		logging.FromContext(ctx).Debug("task not found", slog.String("task_id", id))
		return fmt.Errorf("task with ID %s not found", id)
	}

	if err := s.record(ctx, audit.ActionTaskDeleted, id, diffTasks(task, nil)); err != nil {
		logging.FromContext(ctx).Error("audit append failed", slog.String("task_id", id), slog.String("error", err.Error()))
		return fmt.Errorf("record audit event: %w", err)
	}

	delete(s.tasks, id)
	logging.FromContext(ctx).Info("task deleted", slog.String("task_id", id))
	return nil
}
