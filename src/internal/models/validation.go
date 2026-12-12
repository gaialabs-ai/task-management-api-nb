package models

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Validation limits shared by models, binding tags and handlers.
const (
	TitleMinLength       = 1
	TitleMaxLength       = 200
	DescriptionMaxLength = 2000
	MaxTags              = 20
	TagMinLength         = 1
	TagMaxLength         = 50

	PageSizeMin     = 1
	PageSizeMax     = 100
	PageSizeDefault = 20

	CommentAuthorMinLength = 1
	CommentAuthorMaxLength = 100
	CommentBodyMinLength   = 1
	CommentBodyMaxLength   = 5000

	// Sanity window for due dates (inclusive years). Past dates are allowed.
	DueDateMinYear = 1970
	DueDateMaxYear = 2100
)

// FieldError describes a validation failure for a single field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error implements the error interface.
func (e FieldError) Error() string { return e.Field + ": " + e.Message }

// ValidationErrors is a list of field-level validation failures.
type ValidationErrors []FieldError

// Error implements the error interface.
func (v ValidationErrors) Error() string {
	parts := make([]string, 0, len(v))
	for _, e := range v {
		parts = append(parts, e.Error())
	}
	return strings.Join(parts, "; ")
}

// add appends a field error.
func (v *ValidationErrors) add(field, format string, args ...interface{}) {
	*v = append(*v, FieldError{Field: field, Message: fmt.Sprintf(format, args...)})
}

// orNil returns nil when there are no errors, so callers can compare to nil.
func (v ValidationErrors) orNil() error {
	if len(v) == 0 {
		return nil
	}
	return v
}

func validateTitle(errs *ValidationErrors, title string) {
	n := utf8.RuneCountInString(title)
	switch {
	case strings.TrimSpace(title) == "":
		errs.add("title", "title must not be blank")
	case n < TitleMinLength || n > TitleMaxLength:
		errs.add("title", "title must be between %d and %d characters", TitleMinLength, TitleMaxLength)
	}
}

func validateDescription(errs *ValidationErrors, desc string) {
	if utf8.RuneCountInString(desc) > DescriptionMaxLength {
		errs.add("description", "description must be at most %d characters", DescriptionMaxLength)
	}
}

func validateTags(errs *ValidationErrors, tags []string) {
	if len(tags) > MaxTags {
		errs.add("tags", "at most %d tags are allowed", MaxTags)
	}
	for i, tag := range tags {
		field := fmt.Sprintf("tags[%d]", i)
		n := utf8.RuneCountInString(tag)
		switch {
		case strings.TrimSpace(tag) == "":
			errs.add(field, "tag must not be blank")
		case n < TagMinLength || n > TagMaxLength:
			errs.add(field, "tag must be between %d and %d characters", TagMinLength, TagMaxLength)
		}
	}
}

func validateDueDate(errs *ValidationErrors, d *time.Time) {
	if d == nil {
		return
	}
	if d.IsZero() || d.Year() < DueDateMinYear || d.Year() > DueDateMaxYear {
		errs.add("due_date", "due_date must be a date between years %d and %d", DueDateMinYear, DueDateMaxYear)
	}
}

func validatePageSize(errs *ValidationErrors, size int) {
	if size < PageSizeMin || size > PageSizeMax {
		errs.add("page_size", "page_size must be between %d and %d", PageSizeMin, PageSizeMax)
	}
}

func validatePriority(errs *ValidationErrors, p TaskPriority) {
	if !p.IsValid() {
		errs.add("priority", "invalid priority %q: must be one of low, medium, high, critical", string(p))
	}
}

func validateStatus(errs *ValidationErrors, field string, s TaskStatus) {
	if !s.IsValid() {
		errs.add(field, "invalid status %q: must be one of pending, in_progress, completed, cancelled, on_hold", string(s))
	}
}

// Validate checks the request. An empty priority is allowed (defaults to medium).
func (r CreateTaskRequest) Validate() error {
	var errs ValidationErrors
	validateTitle(&errs, r.Title)
	validateDescription(&errs, r.Description)
	if r.Priority != "" {
		validatePriority(&errs, r.Priority)
	}
	validateTags(&errs, r.Tags)
	validateDueDate(&errs, r.DueDate)
	return errs.orNil()
}

// Validate checks only the fields that are present in the request.
func (r UpdateTaskRequest) Validate() error {
	var errs ValidationErrors
	if r.Title != nil {
		validateTitle(&errs, *r.Title)
	}
	if r.Description != nil {
		validateDescription(&errs, *r.Description)
	}
	if r.Status != nil {
		validateStatus(&errs, "status", *r.Status)
	}
	if r.Priority != nil {
		validatePriority(&errs, *r.Priority)
	}
	validateTags(&errs, r.Tags)
	validateDueDate(&errs, r.DueDate)
	return errs.orNil()
}

// Validate checks the status value.
func (r UpdateTaskStatusRequest) Validate() error {
	var errs ValidationErrors
	validateStatus(&errs, "status", r.Status)
	return errs.orNil()
}

// Validate checks the list query. Empty status and sort_order are allowed.
func (q ListTasksQuery) Validate() error {
	var errs ValidationErrors
	validatePageSize(&errs, q.PageSize)
	if q.Status != "" {
		validateStatus(&errs, "status", q.Status)
	}
	if !q.SortOrder.IsValid() {
		errs.add("sort_order", "invalid sort_order %q: must be one of created_at_asc, created_at_desc, due_date_asc, due_date_desc, priority_asc, priority_desc", string(q.SortOrder))
	}
	return errs.orNil()
}

// Validate checks the search query.
func (q SearchTasksQuery) Validate() error {
	var errs ValidationErrors
	if strings.TrimSpace(q.Query) == "" {
		errs.add("q", "q must not be blank")
	}
	validatePageSize(&errs, q.PageSize)
	return errs.orNil()
}

// Validate checks the comment request.
func (r CreateCommentRequest) Validate() error {
	var errs ValidationErrors
	if a := utf8.RuneCountInString(r.Author); strings.TrimSpace(r.Author) == "" {
		errs.add("author", "author must not be blank")
	} else if a < CommentAuthorMinLength || a > CommentAuthorMaxLength {
		errs.add("author", "author must be between %d and %d characters", CommentAuthorMinLength, CommentAuthorMaxLength)
	}
	if b := utf8.RuneCountInString(r.Body); strings.TrimSpace(r.Body) == "" {
		errs.add("body", "body must not be blank")
	} else if b < CommentBodyMinLength || b > CommentBodyMaxLength {
		errs.add("body", "body must be between %d and %d characters", CommentBodyMinLength, CommentBodyMaxLength)
	}
	return errs.orNil()
}

// IsValid reports whether the sort order is a known value. The empty value
// (no explicit ordering) is accepted.
func (o SortOrder) IsValid() bool {
	switch o {
	case "", SortOrderCreatedAtAsc, SortOrderCreatedAtDesc, SortOrderDueDateAsc,
		SortOrderDueDateDesc, SortOrderPriorityAsc, SortOrderPriorityDesc:
		return true
	default:
		return false
	}
}
