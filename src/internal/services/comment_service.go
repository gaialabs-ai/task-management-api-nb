package services

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apierror"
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

// ListComments returns a page of comments for a task. The default order is
// created_at_asc; ties are broken by ID.
func (s *CommentService) ListComments(taskID string, query models.ListCommentsQuery) (*models.ListCommentsResponse, error) {
	if _, err := s.taskService.GetTask(taskID); err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	comments := s.comments[taskID]
	result := make([]models.Comment, 0, len(comments))
	for _, c := range comments {
		result = append(result, *c)
	}

	var cmp func(a, b models.Comment) int
	switch query.SortOrder {
	case models.CommentSortCreatedAtDesc:
		cmp = pagination.Reverse(compareCommentCreatedAt)
	case models.CommentSortAuthorAsc:
		cmp = compareCommentAuthor
	case models.CommentSortAuthorDesc:
		cmp = pagination.Reverse(compareCommentAuthor)
	default:
		cmp = compareCommentCreatedAt
	}
	pagination.SortWithID(result, cmp, func(c models.Comment) string { return c.ID })

	// Without an explicit page_size all comments are returned, as before
	// pagination was introduced.
	pageSize := len(result)
	if query.PageSize > 0 {
		pageSize = pagination.NormalizePageSize(query.PageSize)
	}
	page, next := pagination.Slice(result, query.Offset, pageSize)

	return &models.ListCommentsResponse{
		Comments:      page,
		NextPageToken: next,
		Total:         len(result),
	}, nil
}

func compareCommentCreatedAt(a, b models.Comment) int { return a.CreatedAt.Compare(b.CreatedAt) }

func compareCommentAuthor(a, b models.Comment) int {
	return strings.Compare(strings.ToLower(a.Author), strings.ToLower(b.Author))
}

// AddComment adds a comment to a task
func (s *CommentService) AddComment(taskID string, req models.CreateCommentRequest) (*models.Comment, error) {
	if _, err := s.taskService.GetTask(taskID); err != nil {
		return nil, err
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
	return comment, nil
}

// DeleteComment removes a comment from a task
func (s *CommentService) DeleteComment(taskID, commentID string) error {
	if _, err := s.taskService.GetTask(taskID); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	comments := s.comments[taskID]
	for i, c := range comments {
		if c.ID == commentID {
			s.comments[taskID] = append(comments[:i], comments[i+1:]...)
			return nil
		}
	}

	return apierror.NotFound(fmt.Sprintf("comment with ID %s not found on task %s", commentID, taskID))
}
