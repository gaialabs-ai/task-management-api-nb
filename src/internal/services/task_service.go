package services

import (
	"cmp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
	"github.com/google/uuid"
)

// TaskService provides task management operations. All input is validated
// here (via the models' Validate methods) so the rules hold outside HTTP too.
type TaskService struct {
	// mu serializes read-modify-write sequences (update/delete); the
	// repository handles its own locking for plain reads.
	mu   sync.Mutex
	repo TaskRepository
}

// NewTaskService creates a task service with an in-memory store and sample data.
func NewTaskService() *TaskService {
	s := NewTaskServiceWithRepo(NewMemoryTaskRepository())
	s.initializeSampleData()
	return s
}

// NewTaskServiceWithRepo creates a task service on top of the given repository
// (no sample data is added).
func NewTaskServiceWithRepo(repo TaskRepository) *TaskService {
	return &TaskService{repo: repo}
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
		if _, err := s.CreateTask(req); err != nil {
			panic("invalid sample data: " + err.Error())
		}
	}
}

// ListTasks returns a paginated list of tasks with optional filters
func (s *TaskService) ListTasks(query models.ListTasksQuery) (*models.ListTasksResponse, error) {
	if err := query.Validate(); err != nil {
		return nil, err
	}

	tasks := s.filterTasks(s.repo.List(), query)
	sortTasks(tasks, query.SortOrder)

	totalCount := len(tasks)

	startIndex := 0
	if query.PageToken != "" {
		// Validated above: a non-negative integer.
		startIndex, _ = strconv.Atoi(query.PageToken)
	}
	if startIndex > totalCount {
		startIndex = totalCount
	}
	endIndex := min(startIndex+query.PageSize, totalCount)

	// Nil (not empty) when the page is empty, so JSON stays "tasks": null as before.
	var page []models.Task
	if startIndex < endIndex {
		page = make([]models.Task, endIndex-startIndex)
		copy(page, tasks[startIndex:endIndex])
	}

	var nextPageToken string
	if endIndex < totalCount {
		nextPageToken = strconv.Itoa(endIndex)
	}

	return &models.ListTasksResponse{
		Tasks:         page,
		NextPageToken: nextPageToken,
		TotalCount:    totalCount,
	}, nil
}

// GetTask retrieves a task by ID. The returned task is a copy.
func (s *TaskService) GetTask(id string) (*models.Task, error) {
	task, err := s.repo.Get(id)
	if err != nil {
		return nil, err
	}
	return &task, nil
}

// CreateTask creates a new task
func (s *TaskService) CreateTask(req models.CreateTaskRequest) (*models.Task, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}

	now := time.Now()
	task := models.Task{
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

	if task.Priority == "" {
		task.Priority = models.TaskPriorityMedium
	}
	if task.Tags == nil {
		task.Tags = []string{}
	}

	if err := s.repo.Save(task); err != nil {
		return nil, err
	}
	// Return a copy detached from the caller's request slices/pointers.
	out := cloneTask(task)
	return &out, nil
}

// UpdateTask updates an existing task. The request is fully validated before
// anything is modified.
func (s *TaskService) UpdateTask(id string, req models.UpdateTaskRequest) (*models.Task, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	task, err := s.repo.Get(id) // already a copy; safe to mutate
	if err != nil {
		return nil, err
	}

	now := time.Now()
	if req.Title != nil {
		task.Title = *req.Title
	}
	if req.Description != nil {
		task.Description = *req.Description
	}
	if req.Status != nil {
		wasCompleted := task.Status == models.TaskStatusCompleted
		task.Status = *req.Status
		switch {
		case task.Status == models.TaskStatusCompleted && !wasCompleted:
			task.CompletedAt = &now
		case task.Status != models.TaskStatusCompleted:
			task.CompletedAt = nil
		}
	}
	if req.Priority != nil {
		task.Priority = *req.Priority
	}
	if req.Tags != nil {
		task.Tags = append([]string{}, req.Tags...)
	}
	if req.AssignedTo != nil {
		task.AssignedTo = cloneStringPtr(req.AssignedTo)
	}
	if req.DueDate != nil {
		task.DueDate = cloneTimePtr(req.DueDate)
	}

	task.UpdatedAt = now
	if err := s.repo.Save(task); err != nil {
		return nil, err
	}
	out := cloneTask(task)
	return &out, nil
}

// UpdateTaskStatus updates the status of a task
func (s *TaskService) UpdateTaskStatus(id string, status models.TaskStatus) (*models.Task, error) {
	if err := (models.UpdateTaskStatusRequest{Status: status}).Validate(); err != nil {
		return nil, err
	}
	return s.UpdateTask(id, models.UpdateTaskRequest{
		Status: &status,
	})
}

// GetStats returns aggregate counts of tasks grouped by status and priority.
// All known status and priority keys are present in the response (zero-initialized
// when empty) so consumers can rely on a stable shape.
func (s *TaskService) GetStats() *models.TaskStats {
	tasks := s.repo.List()

	stats := &models.TaskStats{
		Total: len(tasks),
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

	for _, task := range tasks {
		stats.ByStatus[task.Status]++
		stats.ByPriority[task.Priority]++
	}

	return stats
}

// SearchTasks performs a case-insensitive full-text search across task titles,
// descriptions, and tags. Returns matching tasks ordered by relevance (title
// matches first, then description, then tags), ties broken by ID. The query
// is trimmed before it is validated and matched.
func (s *TaskService) SearchTasks(query models.SearchTasksQuery) (*models.SearchTasksResponse, error) {
	query.Query = strings.TrimSpace(query.Query)
	if err := query.Validate(); err != nil {
		return nil, err
	}

	q := strings.ToLower(query.Query)
	type scored struct {
		task  models.Task
		score int
	}

	var matches []scored
	for _, task := range s.repo.List() {
		score := 0
		if strings.Contains(strings.ToLower(task.Title), q) {
			score += 3
		}
		if strings.Contains(strings.ToLower(task.Description), q) {
			score += 2
		}
		for _, tag := range task.Tags {
			if strings.Contains(strings.ToLower(tag), q) {
				score++
				break
			}
		}
		if score > 0 {
			matches = append(matches, scored{task: task, score: score})
		}
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].task.ID < matches[j].task.ID
	})

	limit := min(query.PageSize, len(matches))
	tasks := make([]models.Task, 0, limit)
	for _, m := range matches[:limit] {
		tasks = append(tasks, m.task)
	}

	return &models.SearchTasksResponse{
		Tasks:      tasks,
		TotalCount: len(matches),
		Query:      query.Query,
	}, nil
}

// DeleteTask deletes a task by ID
func (s *TaskService) DeleteTask(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.repo.Delete(id)
}

// filterTasks applies the (already validated) filters to the task list.
func (s *TaskService) filterTasks(tasks []models.Task, query models.ListTasksQuery) []models.Task {
	var wantTags []string
	if query.Tags != "" {
		for _, tag := range strings.Split(query.Tags, ",") {
			wantTags = append(wantTags, strings.TrimSpace(tag))
		}
	}

	filtered := make([]models.Task, 0, len(tasks))
	for _, task := range tasks {
		if query.Status != "" && task.Status != query.Status {
			continue
		}
		if query.AssignedTo != "" && (task.AssignedTo == nil || *task.AssignedTo != query.AssignedTo) {
			continue
		}
		hasAll := true
		for _, tag := range wantTags {
			if !containsString(task.Tags, tag) {
				hasAll = false
				break
			}
		}
		if hasAll {
			filtered = append(filtered, task)
		}
	}
	return filtered
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// cmpDueDate orders by due date with tasks lacking a due date always last.
func cmpDueDate(a, b *time.Time, desc bool) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	case desc:
		return b.Compare(*a)
	default:
		return a.Compare(*b)
	}
}

// sortTasks sorts tasks in place. Every order is total: ties fall back to ID.
// An empty order sorts like created_at_asc.
func sortTasks(tasks []models.Task, order models.SortOrder) {
	sort.Slice(tasks, func(i, j int) bool {
		a, b := tasks[i], tasks[j]
		var c int
		switch order {
		case models.SortOrderCreatedAtDesc:
			c = b.CreatedAt.Compare(a.CreatedAt)
		case models.SortOrderDueDateAsc:
			c = cmpDueDate(a.DueDate, b.DueDate, false)
		case models.SortOrderDueDateDesc:
			c = cmpDueDate(a.DueDate, b.DueDate, true)
		case models.SortOrderPriorityAsc:
			c = cmp.Compare(a.Priority.GetValue(), b.Priority.GetValue())
		case models.SortOrderPriorityDesc:
			c = cmp.Compare(b.Priority.GetValue(), a.Priority.GetValue())
		default:
			c = a.CreatedAt.Compare(b.CreatedAt)
		}
		if c != 0 {
			return c < 0
		}
		if c = a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c < 0
		}
		return a.ID < b.ID
	})
}
