package services

import (
	"time"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
	"github.com/google/uuid"
)

// TaskLookup is the part of the task service the comment service needs.
type TaskLookup interface {
	GetTask(id string) (*models.Task, error)
}

// CommentService provides task comment management operations
type CommentService struct {
	repo  CommentRepository
	tasks TaskLookup
}

// NewCommentService creates a comment service backed by an in-memory repository.
func NewCommentService(tasks TaskLookup) *CommentService {
	return NewCommentServiceWithRepo(tasks, NewMemoryCommentRepository())
}

// NewCommentServiceWithRepo creates a comment service using the given repository.
func NewCommentServiceWithRepo(tasks TaskLookup, repo CommentRepository) *CommentService {
	return &CommentService{repo: repo, tasks: tasks}
}

// ListComments returns all comments for a task, sorted by creation time
func (s *CommentService) ListComments(taskID string) (*models.ListCommentsResponse, error) {
	if _, err := s.tasks.GetTask(taskID); err != nil {
		return nil, err
	}

	result := s.repo.List(taskID)
	sortComments(result)

	return &models.ListCommentsResponse{
		Comments: result,
		Total:    len(result),
	}, nil
}

// AddComment adds a comment to a task
func (s *CommentService) AddComment(taskID string, req models.CreateCommentRequest) (*models.Comment, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if _, err := s.tasks.GetTask(taskID); err != nil {
		return nil, err
	}

	now := time.Now()
	comment := models.Comment{
		ID:        uuid.New().String(),
		TaskID:    taskID,
		Author:    req.Author,
		Body:      req.Body,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.repo.Save(comment); err != nil {
		return nil, err
	}
	return &comment, nil
}

// DeleteComment removes a comment from a task
func (s *CommentService) DeleteComment(taskID, commentID string) error {
	if _, err := s.tasks.GetTask(taskID); err != nil {
		return err
	}
	return s.repo.Delete(taskID, commentID)
}
