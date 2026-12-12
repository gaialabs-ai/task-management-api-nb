package models

import (
	"time"
	"unicode/utf8"
)

// Comment limits.
const (
	MaxCommentAuthorLength = 100
	MaxCommentBodyLength   = 5000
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
	Comments []Comment `json:"comments"`
	Total    int       `json:"total"`
}

// Validate checks the comment request: author and body must be non-blank and within limits.
func (r CreateCommentRequest) Validate() error {
	var errs ValidationErrors
	if isBlank(r.Author) {
		errs.add("author", "must not be blank")
	} else if utf8.RuneCountInString(r.Author) > MaxCommentAuthorLength {
		errs.add("author", "must be at most %d characters", MaxCommentAuthorLength)
	}
	if isBlank(r.Body) {
		errs.add("body", "must not be blank")
	} else if utf8.RuneCountInString(r.Body) > MaxCommentBodyLength {
		errs.add("body", "must be at most %d characters", MaxCommentBodyLength)
	}
	return errs.OrNil()
}
