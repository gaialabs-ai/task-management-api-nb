package services

import (
	"context"
	"fmt"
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
}

// NewCommentService creates a new comment service instance
func NewCommentService(taskService *TaskService) *CommentService {
	return &CommentService{
		comments:    make(map[string][]*models.Comment),
		taskService: taskService,
	}
}

// ListComments returns a page of comments for a task, sorted by creation time
// (ties broken by ID).
func (s *CommentService) ListComments(ctx context.Context, taskID string, query models.ListCommentsQuery) (*models.ListCommentsResponse, error) {
	if _, err := s.taskService.GetTask(ctx, taskID); err != nil {
		return nil, fmt.Errorf("task with ID %s not found", taskID)
	}
	pageSize, err := pagination.NormalizePageSize(query.PageSize)
	if err != nil {
		logging.FromContext(ctx).Warn("comment list rejected", "task_id", taskID, "error", err)
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	comments := s.comments[taskID]
	all := make([]models.Comment, 0, len(comments))
	for _, c := range comments {
		all = append(all, *c)
	}

	sort.Slice(all, func(i, j int) bool {
		if !all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].CreatedAt.Before(all[j].CreatedAt)
		}
		return all[i].ID < all[j].ID
	})

	page, err := pagination.Paginate(all, pageSize, query.PageToken, pagination.Fingerprint("comments", taskID),
		func(c models.Comment) string { return c.ID })
	if err != nil {
		logging.FromContext(ctx).Warn("comment list rejected", "task_id", taskID, "error", err)
		return nil, err
	}

	logging.FromContext(ctx).Debug("comments listed", "task_id", taskID, "total", page.Total, "returned", len(page.Items))

	return &models.ListCommentsResponse{
		Comments:      page.Items,
		Total:         page.Total,
		NextPageToken: page.NextToken,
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
	logging.FromContext(ctx).Info("comment added", "task_id", taskID, "comment_id", comment.ID)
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
			logging.FromContext(ctx).Info("comment deleted", "task_id", taskID, "comment_id", commentID)
			return nil
		}
	}

	logging.FromContext(ctx).Warn("comment not found", "task_id", taskID, "comment_id", commentID)
	return fmt.Errorf("comment with ID %s not found on task %s", commentID, taskID)
}
