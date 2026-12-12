package models

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Validation limits shared by models, handlers and tests.
const (
	TitleMinLength       = 1
	TitleMaxLength       = 200
	DescriptionMaxLength = 5000
	MaxTags              = 20
	TagMinLength         = 1
	TagMaxLength         = 50
	PageSizeMin          = 1
	PageSizeMax          = 100
	DefaultPageSize      = 20
	AuthorMinLength      = 1
	AuthorMaxLength      = 100
	CommentBodyMinLength = 1
	CommentBodyMaxLength = 5000
)

// FieldError describes a validation failure for a single field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationErrors is a collection of field errors; it implements error.
type ValidationErrors []FieldError

// Error implements the error interface.
func (v ValidationErrors) Error() string {
	parts := make([]string, 0, len(v))
	for _, fe := range v {
		parts = append(parts, fe.Field+": "+fe.Message)
	}
	return strings.Join(parts, "; ")
}

func (v *ValidationErrors) add(field, format string, args ...interface{}) {
	*v = append(*v, FieldError{Field: field, Message: fmt.Sprintf(format, args...)})
}

// orNil returns nil (an untyped nil error) when there are no errors.
func (v ValidationErrors) orNil() error {
	if len(v) == 0 {
		return nil
	}
	return v
}

func validateTitle(errs *ValidationErrors, title string) {
	switch {
	case strings.TrimSpace(title) == "":
		errs.add("title", "title is required and must not be blank")
	case utf8.RuneCountInString(title) > TitleMaxLength:
		errs.add("title", "title must be at most %d characters", TitleMaxLength)
	}
}

func validateDescription(errs *ValidationErrors, d string) {
	if utf8.RuneCountInString(d) > DescriptionMaxLength {
		errs.add("description", "description must be at most %d characters", DescriptionMaxLength)
	}
}

func validateTags(errs *ValidationErrors, tags []string) {
	if len(tags) > MaxTags {
		errs.add("tags", "at most %d tags are allowed", MaxTags)
	}
	for i, t := range tags {
		field := fmt.Sprintf("tags[%d]", i)
		if strings.TrimSpace(t) == "" {
			errs.add(field, "tag must not be blank")
		} else if utf8.RuneCountInString(t) > TagMaxLength {
			errs.add(field, "tag must be at most %d characters", TagMaxLength)
		}
	}
}

func validatePageSize(errs *ValidationErrors, n int) {
	if n < PageSizeMin || n > PageSizeMax {
		errs.add("page_size", "page_size must be between %d and %d", PageSizeMin, PageSizeMax)
	}
}

// IsValid reports whether the sort order is a known value.
func (s SortOrder) IsValid() bool {
	switch s {
	case SortOrderCreatedAtAsc, SortOrderCreatedAtDesc, SortOrderDueDateAsc,
		SortOrderDueDateDesc, SortOrderPriorityAsc, SortOrderPriorityDesc:
		return true
	default:
		return false
	}
}

// Validate validates a create task request.
func (r CreateTaskRequest) Validate() error {
	var errs ValidationErrors
	validateTitle(&errs, r.Title)
	validateDescription(&errs, r.Description)
	if r.Priority != "" && !r.Priority.IsValid() {
		errs.add("priority", "invalid priority: %s", r.Priority)
	}
	validateTags(&errs, r.Tags)
	if r.DueDate != nil && r.DueDate.IsZero() {
		errs.add("due_date", "due_date must not be the zero time")
	}
	return errs.orNil()
}

// Validate validates only the provided fields of an update request.
func (r UpdateTaskRequest) Validate() error {
	var errs ValidationErrors
	if r.Title != nil {
		validateTitle(&errs, *r.Title)
	}
	if r.Description != nil {
		validateDescription(&errs, *r.Description)
	}
	if r.Status != nil && !r.Status.IsValid() {
		errs.add("status", "invalid status: %s", *r.Status)
	}
	if r.Priority != nil && !r.Priority.IsValid() {
		errs.add("priority", "invalid priority: %s", *r.Priority)
	}
	validateTags(&errs, r.Tags)
	if r.DueDate != nil && r.DueDate.IsZero() {
		errs.add("due_date", "due_date must not be the zero time")
	}
	return errs.orNil()
}

// Validate validates a status update request.
func (r UpdateTaskStatusRequest) Validate() error {
	var errs ValidationErrors
	if r.Status == "" {
		errs.add("status", "status is required")
	} else if !r.Status.IsValid() {
		errs.add("status", "invalid status: %s", r.Status)
	}
	return errs.orNil()
}

// Validate validates list query parameters.
func (q ListTasksQuery) Validate() error {
	var errs ValidationErrors
	validatePageSize(&errs, q.PageSize)
	if q.Status != "" && !q.Status.IsValid() {
		errs.add("status", "invalid status: %s", q.Status)
	}
	if q.SortOrder != "" && !q.SortOrder.IsValid() {
		errs.add("sort_order", "invalid sort_order: %s", q.SortOrder)
	}
	return errs.orNil()
}

// Validate validates search query parameters.
func (q SearchTasksQuery) Validate() error {
	var errs ValidationErrors
	if strings.TrimSpace(q.Query) == "" {
		errs.add("q", "q is required and must not be blank")
	}
	validatePageSize(&errs, q.PageSize)
	return errs.orNil()
}

// Validate validates a create comment request.
func (r CreateCommentRequest) Validate() error {
	var errs ValidationErrors
	if strings.TrimSpace(r.Author) == "" {
		errs.add("author", "author is required and must not be blank")
	} else if utf8.RuneCountInString(r.Author) > AuthorMaxLength {
		errs.add("author", "author must be at most %d characters", AuthorMaxLength)
	}
	if strings.TrimSpace(r.Body) == "" {
		errs.add("body", "body is required and must not be blank")
	} else if utf8.RuneCountInString(r.Body) > CommentBodyMaxLength {
		errs.add("body", "body must be at most %d characters", CommentBodyMaxLength)
	}
	return errs.orNil()
}
