package models

import (
	"errors"
	"fmt"
	"time"
)

// ErrInvalidFilter is returned (wrapped) when a filter query parameter is invalid.
var ErrInvalidFilter = errors.New("invalid filter")

// ParseFilterTime parses an RFC 3339 timestamp or a YYYY-MM-DD date (UTC).
func ParseFilterTime(name, value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return &t, nil
	}
	if t, err := time.Parse("2006-01-02", value); err == nil {
		return &t, nil
	}
	return nil, fmt.Errorf("%w: %s must be an RFC 3339 timestamp or YYYY-MM-DD date", ErrInvalidFilter, name)
}

func parseRange(afterName, after, beforeName, before string) (a, b *time.Time, err error) {
	if a, err = ParseFilterTime(afterName, after); err != nil {
		return nil, nil, err
	}
	if b, err = ParseFilterTime(beforeName, before); err != nil {
		return nil, nil, err
	}
	if a != nil && b != nil && a.After(*b) {
		return nil, nil, fmt.Errorf("%w: %s must not be later than %s", ErrInvalidFilter, afterName, beforeName)
	}
	return a, b, nil
}

// TaskFilterParams holds the raw filter query parameters shared by the task
// list and task search endpoints.
type TaskFilterParams struct {
	Priority      string `form:"priority"`
	CreatedBy     string `form:"created_by"`
	CreatedAfter  string `form:"created_after"`
	CreatedBefore string `form:"created_before"`
	UpdatedAfter  string `form:"updated_after"`
	UpdatedBefore string `form:"updated_before"`
}

// TaskFilter is the validated form of TaskFilterParams. Date ranges are inclusive.
type TaskFilter struct {
	Priority      TaskPriority
	CreatedBy     string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	UpdatedAfter  *time.Time
	UpdatedBefore *time.Time
}

// Parse validates the raw parameters.
func (p TaskFilterParams) Parse() (TaskFilter, error) {
	f := TaskFilter{Priority: TaskPriority(p.Priority), CreatedBy: p.CreatedBy}
	if f.Priority != "" && !f.Priority.IsValid() {
		return f, fmt.Errorf("%w: invalid priority: %s", ErrInvalidFilter, p.Priority)
	}
	var err error
	if f.CreatedAfter, f.CreatedBefore, err = parseRange("created_after", p.CreatedAfter, "created_before", p.CreatedBefore); err != nil {
		return f, err
	}
	if f.UpdatedAfter, f.UpdatedBefore, err = parseRange("updated_after", p.UpdatedAfter, "updated_before", p.UpdatedBefore); err != nil {
		return f, err
	}
	return f, nil
}

// Matches reports whether the task satisfies the filter.
func (f TaskFilter) Matches(t *Task) bool {
	if f.Priority != "" && t.Priority != f.Priority {
		return false
	}
	if f.CreatedBy != "" && t.CreatedBy != f.CreatedBy {
		return false
	}
	return inRange(t.CreatedAt, f.CreatedAfter, f.CreatedBefore) && inRange(t.UpdatedAt, f.UpdatedAfter, f.UpdatedBefore)
}

func inRange(v time.Time, after, before *time.Time) bool {
	if after != nil && v.Before(*after) {
		return false
	}
	if before != nil && v.After(*before) {
		return false
	}
	return true
}

// CommentFilterParams holds the raw filter query parameters for listing comments.
type CommentFilterParams struct {
	Author        string `form:"author"`
	CreatedAfter  string `form:"created_after"`
	CreatedBefore string `form:"created_before"`
}

// CommentFilter is the validated form of CommentFilterParams.
type CommentFilter struct {
	Author        string
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
}

// Parse validates the raw parameters.
func (p CommentFilterParams) Parse() (CommentFilter, error) {
	f := CommentFilter{Author: p.Author}
	var err error
	f.CreatedAfter, f.CreatedBefore, err = parseRange("created_after", p.CreatedAfter, "created_before", p.CreatedBefore)
	return f, err
}

// Matches reports whether the comment satisfies the filter.
func (f CommentFilter) Matches(c *Comment) bool {
	if f.Author != "" && c.Author != f.Author {
		return false
	}
	return inRange(c.CreatedAt, f.CreatedAfter, f.CreatedBefore)
}

// ListCommentsQuery represents query parameters for listing comments.
type ListCommentsQuery struct {
	PageSize  int    `form:"page_size,default=20" binding:"min=1,max=100"`
	PageToken string `form:"page_token"`
	CommentFilterParams
	Filter CommentFilter `form:"-"`
}
