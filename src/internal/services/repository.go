package services

import (
	"sort"
	"sync"
	"time"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
)

// TaskRepository is the coarse storage interface for tasks. Implementations
// must be safe for concurrent use and must never expose internal state: every
// value passed in or returned is an independent copy.
type TaskRepository interface {
	// Get returns the task or an error wrapping apperrors.ErrNotFound.
	Get(id string) (models.Task, error)
	// List returns all tasks in no particular order.
	List() []models.Task
	// Save inserts or replaces the task keyed by its ID.
	Save(task models.Task) error
	// Delete removes the task or returns an error wrapping apperrors.ErrNotFound.
	Delete(id string) error
}

// CommentRepository is the storage interface for task comments, with the
// same copy semantics as TaskRepository.
type CommentRepository interface {
	// Get returns a comment on a task or an error wrapping apperrors.ErrNotFound.
	Get(taskID, id string) (models.Comment, error)
	// List returns a task's comments in insertion order.
	List(taskID string) []models.Comment
	// Save inserts or replaces the comment keyed by (TaskID, ID).
	Save(comment models.Comment) error
	// Delete removes a comment or returns an error wrapping apperrors.ErrNotFound.
	Delete(taskID, id string) error
}

// cloneTask deep-copies a task (tags and all pointer fields).
func cloneTask(t models.Task) models.Task {
	if t.Tags != nil {
		t.Tags = append(make([]string, 0, len(t.Tags)), t.Tags...)
	}
	t.AssignedTo = cloneStringPtr(t.AssignedTo)
	t.DueDate = cloneTimePtr(t.DueDate)
	t.CompletedAt = cloneTimePtr(t.CompletedAt)
	return t
}

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneTimePtr(p *time.Time) *time.Time {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// memoryTaskRepository is the in-memory TaskRepository.
type memoryTaskRepository struct {
	mu    sync.RWMutex
	tasks map[string]models.Task
}

// NewMemoryTaskRepository returns an empty in-memory TaskRepository.
func NewMemoryTaskRepository() TaskRepository {
	return &memoryTaskRepository{tasks: make(map[string]models.Task)}
}

func (r *memoryTaskRepository) Get(id string) (models.Task, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tasks[id]
	if !ok {
		return models.Task{}, apperrors.NotFound("task", id)
	}
	return cloneTask(t), nil
}

func (r *memoryTaskRepository) List() []models.Task {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]models.Task, 0, len(r.tasks))
	for _, t := range r.tasks {
		out = append(out, cloneTask(t))
	}
	return out
}

func (r *memoryTaskRepository) Save(task models.Task) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tasks[task.ID] = cloneTask(task)
	return nil
}

func (r *memoryTaskRepository) Delete(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tasks[id]; !ok {
		return apperrors.NotFound("task", id)
	}
	delete(r.tasks, id)
	return nil
}

// memoryCommentRepository is the in-memory CommentRepository.
type memoryCommentRepository struct {
	mu       sync.RWMutex
	comments map[string][]models.Comment // taskID -> comments in insertion order
}

// NewMemoryCommentRepository returns an empty in-memory CommentRepository.
func NewMemoryCommentRepository() CommentRepository {
	return &memoryCommentRepository{comments: make(map[string][]models.Comment)}
}

func (r *memoryCommentRepository) Get(taskID, id string) (models.Comment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, c := range r.comments[taskID] {
		if c.ID == id {
			return c, nil
		}
	}
	return models.Comment{}, apperrors.NotFoundOn("comment", id, "task", taskID)
}

func (r *memoryCommentRepository) List(taskID string) []models.Comment {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]models.Comment{}, r.comments[taskID]...)
}

func (r *memoryCommentRepository) Save(comment models.Comment) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.comments[comment.TaskID]
	for i, c := range list {
		if c.ID == comment.ID {
			list[i] = comment
			return nil
		}
	}
	r.comments[comment.TaskID] = append(list, comment)
	return nil
}

func (r *memoryCommentRepository) Delete(taskID, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.comments[taskID]
	for i, c := range list {
		if c.ID == id {
			r.comments[taskID] = append(list[:i:i], list[i+1:]...)
			return nil
		}
	}
	return apperrors.NotFoundOn("comment", id, "task", taskID)
}

// sortComments orders comments by creation time, preserving insertion order
// for equal timestamps.
func sortComments(c []models.Comment) {
	sort.SliceStable(c, func(i, j int) bool { return c[i].CreatedAt.Before(c[j].CreatedAt) })
}
