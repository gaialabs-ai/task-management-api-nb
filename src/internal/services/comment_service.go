package services

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/google/uuid"
)

// CommentService provides task comment management operations
type CommentService struct {
	mu          sync.RWMutex
	comments    map[string][]*models.Comment // taskID -> comments
	taskService *TaskService
}

// NewCommentService creates a new comment service instance
func NewCommentService(taskService *TaskService) *CommentService {
	return &CommentService{
		comments:    make(map[string][]*models.Comment),
		taskService: taskService,
	}
}

// ListComments returns all comments for a task, sorted by creation time
func (s *CommentService) ListComments(ctx context.Context, taskID string) (*models.ListCommentsResponse, error) {
	if _, err := s.taskService.GetTask(ctx, taskID); err != nil {
		return nil, fmt.Errorf("task with ID %s not found", taskID)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	comments := s.comments[taskID]
	result := make([]models.Comment, 0, len(comments))
	for _, c := range comments {
		result = append(result, *c)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})

	logging.FromContext(ctx).Debug("comments listed",
		slog.String("task_id", taskID),
		slog.Int("count", len(result)),
	)

	return &models.ListCommentsResponse{
		Comments: result,
		Total:    len(result),
	}, nil
}

// AddComment adds a comment to a task
func (s *CommentService) AddComment(ctx context.Context, taskID string, req models.CreateCommentRequest) (*models.Comment, error) {
	if _, err := s.taskService.GetTask(ctx, taskID); err != nil {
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
	logging.FromContext(ctx).Info("comment added",
		slog.String("task_id", taskID),
		slog.String("comment_id", comment.ID),
	)
	return comment, nil
}

// DeleteComment removes a comment from a task
func (s *CommentService) DeleteComment(ctx context.Context, taskID, commentID string) error {
	if _, err := s.taskService.GetTask(ctx, taskID); err != nil {
		return fmt.Errorf("task with ID %s not found", taskID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	comments := s.comments[taskID]
	for i, c := range comments {
		if c.ID == commentID {
			s.comments[taskID] = append(comments[:i], comments[i+1:]...)
			logging.FromContext(ctx).Info("comment deleted",
				slog.String("task_id", taskID),
				slog.String("comment_id", commentID),
			)
			return nil
		}
	}

	logging.FromContext(ctx).Debug("comment not found",
		slog.String("task_id", taskID),
		slog.String("comment_id", commentID),
	)
	return fmt.Errorf("comment with ID %s not found on task %s", commentID, taskID)
}
