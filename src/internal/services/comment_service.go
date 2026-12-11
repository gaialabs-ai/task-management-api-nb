package services

import (
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
	"github.com/google/uuid"
)

// CommentService provides task comment management operations
type CommentService struct {
	mu          sync.RWMutex
	comments    map[string][]*models.Comment // taskID -> comments
	taskService *TaskService
	logger      *slog.Logger
}

// CommentServiceOption configures a CommentService.
type CommentServiceOption func(*CommentService)

// WithCommentLogger sets the logger used for business-event logs. A nil logger
// is ignored. The default logger discards all output.
func WithCommentLogger(l *slog.Logger) CommentServiceOption {
	return func(s *CommentService) {
		if l != nil {
			s.logger = l
		}
	}
}

// NewCommentService creates a new comment service instance
func NewCommentService(taskService *TaskService, opts ...CommentServiceOption) *CommentService {
	s := &CommentService{
		comments:    make(map[string][]*models.Comment),
		taskService: taskService,
		logger:      logging.Discard(),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// ListComments returns a filtered, paginated page of comments for a task,
// sorted by creation time (ties broken by ID). Total counts all matches.
func (s *CommentService) ListComments(taskID string, query models.ListCommentsQuery) (*models.ListCommentsResponse, error) {
	if _, err := s.taskService.GetTask(taskID); err != nil {
		return nil, fmt.Errorf("task with ID %s not found", taskID)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	comments := s.comments[taskID]
	result := make([]models.Comment, 0, len(comments))
	for _, c := range comments {
		if query.Filter.Matches(c) {
			result = append(result, *c)
		}
	}

	sort.SliceStable(result, func(i, j int) bool {
		if !result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].CreatedAt.Before(result[j].CreatedAt)
		}
		return result[i].ID < result[j].ID
	})

	page, next, err := pagination.Paginate(result, query.PageSize, query.PageToken)
	if err != nil {
		return nil, err
	}
	if page == nil {
		page = []models.Comment{}
	}

	return &models.ListCommentsResponse{
		Comments:      page,
		Total:         len(result),
		NextPageToken: next,
	}, nil
}

// AddComment adds a comment to a task
func (s *CommentService) AddComment(taskID string, req models.CreateCommentRequest) (*models.Comment, error) {
	if _, err := s.taskService.GetTask(taskID); err != nil {
		return nil, fmt.Errorf("task with ID %s not found", taskID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	comment := &models.Comment{
		ID:        uuid.New().String(),
		TaskID:    taskID,
		Author:    req.Author,
		Body:      req.Body,
		CreatedAt: now,
		UpdatedAt: now,
	}

	s.comments[taskID] = append(s.comments[taskID], comment)
	s.logger.Debug("comment stored", "task_id", taskID, "comment_id", comment.ID)
	return comment, nil
}

// DeleteComment removes a comment from a task
func (s *CommentService) DeleteComment(taskID, commentID string) error {
	if _, err := s.taskService.GetTask(taskID); err != nil {
		return fmt.Errorf("task with ID %s not found", taskID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	comments := s.comments[taskID]
	for i, c := range comments {
		if c.ID == commentID {
			s.comments[taskID] = append(comments[:i], comments[i+1:]...)
			s.logger.Debug("comment removed", "task_id", taskID, "comment_id", commentID)
			return nil
		}
	}

	return fmt.Errorf("comment with ID %s not found on task %s", commentID, taskID)
}
