package models

import "github.com/cloudstreet-dev/task-management-api-nb/internal/validation"

// Validate checks the request against the validation rules. It returns an
// *apperrors.ValidationError describing every failing field, or nil.
func (r CreateTaskRequest) Validate() error { return validation.Struct(r) }

// Validate checks the request against the validation rules.
func (r UpdateTaskRequest) Validate() error { return validation.Struct(r) }

// Validate checks the request against the validation rules.
func (r UpdateTaskStatusRequest) Validate() error { return validation.Struct(r) }

// Validate checks the query against the validation rules.
func (q SearchTasksQuery) Validate() error { return validation.Struct(q) }

// Validate checks the query against the validation rules.
func (q ListTasksQuery) Validate() error { return validation.Struct(q) }

// Validate checks the request against the validation rules.
func (r CreateCommentRequest) Validate() error { return validation.Struct(r) }

func init() {
	validation.RegisterEnum("taskstatus", enumStrings(AllTaskStatuses))
	validation.RegisterEnum("taskpriority", enumStrings(AllTaskPriorities))
	validation.RegisterEnum("sortorder", enumStrings(AllSortOrders))
}

func enumStrings[T ~string](vals []T) []string {
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = string(v)
	}
	return out
}
