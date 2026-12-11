package models

import (
	"time"
)

// Comment represents a comment/note attached to a task
type Comment struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"task_id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CreateCommentRequest represents a request to add a comment to a task
type CreateCommentRequest struct {
	Author string `json:"author" binding:"required,min=1,max=100"`
	Body   string `json:"body" binding:"required,min=1,max=5000"`
}

// ListCommentsResponse represents the response for listing comments on a task
type ListCommentsResponse struct {
	Comments      []Comment `json:"comments"`
	NextPageToken string    `json:"next_page_token,omitempty"`
	Total         int       `json:"total"`
}

// CommentSortOrder represents the sort order for comment listing
type CommentSortOrder string

const (
	CommentSortCreatedAtAsc  CommentSortOrder = "created_at_asc"
	CommentSortCreatedAtDesc CommentSortOrder = "created_at_desc"
	CommentSortAuthorAsc     CommentSortOrder = "author_asc"
	CommentSortAuthorDesc    CommentSortOrder = "author_desc"
)

// IsValid reports whether the comment sort order is a known value
func (o CommentSortOrder) IsValid() bool {
	switch o {
	case CommentSortCreatedAtAsc, CommentSortCreatedAtDesc,
		CommentSortAuthorAsc, CommentSortAuthorDesc:
		return true
	default:
		return false
	}
}

// ListCommentsQuery holds the paging and sorting options for listing comments.
// Handlers validate the raw query parameters and fill it in.
type ListCommentsQuery struct {
	PageSize  int
	Offset    int
	SortOrder CommentSortOrder
}
