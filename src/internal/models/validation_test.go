package models

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sp(s string) *string { return &s }

func tp(t time.Time) *time.Time { return &t }

func stp(s TaskStatus) *TaskStatus { return &s }

func ptp(p TaskPriority) *TaskPriority { return &p }

func manyTags(n int) []string {
	tags := make([]string, n)
	for i := range tags {
		tags[i] = "t"
	}
	return tags
}

// fields extracts the field names from an error returned by Validate().
func fields(t *testing.T, err error) []string {
	t.Helper()
	if err == nil {
		return nil
	}
	ve, ok := err.(ValidationErrors)
	require.True(t, ok, "expected ValidationErrors, got %T", err)
	out := make([]string, 0, len(ve))
	for _, e := range ve {
		assert.NotEmpty(t, e.Message)
		out = append(out, e.Field)
	}
	return out
}

func TestEnumIsValid(t *testing.T) {
	statuses := map[TaskStatus]bool{
		TaskStatusPending: true, TaskStatusInProgress: true, TaskStatusCompleted: true,
		TaskStatusCancelled: true, TaskStatusOnHold: true,
		"": false, "PENDING": false, "done": false, " pending": false,
	}
	for s, want := range statuses {
		assert.Equal(t, want, s.IsValid(), "status %q", s)
	}
	priorities := map[TaskPriority]bool{
		TaskPriorityLow: true, TaskPriorityMedium: true, TaskPriorityHigh: true, TaskPriorityCritical: true,
		"": false, "urgent": false, "HIGH": false,
	}
	for p, want := range priorities {
		assert.Equal(t, want, p.IsValid(), "priority %q", p)
	}
	orders := map[SortOrder]bool{
		"": true, SortOrderCreatedAtAsc: true, SortOrderCreatedAtDesc: true, SortOrderDueDateAsc: true,
		SortOrderDueDateDesc: true, SortOrderPriorityAsc: true, SortOrderPriorityDesc: true,
		"title_asc": false, "CREATED_AT_ASC": false, "created_at": false,
	}
	for o, want := range orders {
		assert.Equal(t, want, o.IsValid(), "sort order %q", o)
	}
}

func TestPriorityGetValue(t *testing.T) {
	assert.Equal(t, 1, TaskPriorityLow.GetValue())
	assert.Equal(t, 2, TaskPriorityMedium.GetValue())
	assert.Equal(t, 3, TaskPriorityHigh.GetValue())
	assert.Equal(t, 4, TaskPriorityCritical.GetValue())
	assert.Equal(t, 2, TaskPriority("bogus").GetValue())
}

func TestValidationErrorsError(t *testing.T) {
	assert.Equal(t, "a: b", FieldError{Field: "a", Message: "b"}.Error())
	ve := ValidationErrors{{Field: "a", Message: "b"}, {Field: "c", Message: "d"}}
	assert.Equal(t, "a: b; c: d", ve.Error())
	assert.NoError(t, ValidationErrors(nil).orNil())
}

func TestCreateTaskRequestValidate(t *testing.T) {
	tests := []struct {
		name string
		req  CreateTaskRequest
		want []string
	}{
		{"minimal valid", CreateTaskRequest{Title: "x"}, nil},
		{"full valid", CreateTaskRequest{Title: "T", Description: "d", Priority: TaskPriorityHigh, Tags: []string{"a", "b"}, AssignedTo: sp("bob"), DueDate: tp(time.Now())}, nil},
		{"title 1 char", CreateTaskRequest{Title: "a"}, nil},
		{"title 200 chars", CreateTaskRequest{Title: strings.Repeat("a", 200)}, nil},
		{"title 200 multibyte runes", CreateTaskRequest{Title: strings.Repeat("é", 200)}, nil},
		{"title empty", CreateTaskRequest{Title: ""}, []string{"title"}},
		{"title 201 chars", CreateTaskRequest{Title: strings.Repeat("a", 201)}, []string{"title"}},
		{"title whitespace only", CreateTaskRequest{Title: "   \t\n"}, []string{"title"}},
		{"description at limit", CreateTaskRequest{Title: "x", Description: strings.Repeat("d", DescriptionMaxLength)}, nil},
		{"description over limit", CreateTaskRequest{Title: "x", Description: strings.Repeat("d", DescriptionMaxLength+1)}, []string{"description"}},
		{"empty priority allowed", CreateTaskRequest{Title: "x", Priority: ""}, nil},
		{"invalid priority", CreateTaskRequest{Title: "x", Priority: "urgent"}, []string{"priority"}},
		{"20 tags ok", CreateTaskRequest{Title: "x", Tags: manyTags(MaxTags)}, nil},
		{"21 tags fail", CreateTaskRequest{Title: "x", Tags: manyTags(MaxTags + 1)}, []string{"tags"}},
		{"tag 50 chars ok", CreateTaskRequest{Title: "x", Tags: []string{strings.Repeat("a", 50)}}, nil},
		{"tag 51 chars fail", CreateTaskRequest{Title: "x", Tags: []string{"ok", strings.Repeat("a", 51)}}, []string{"tags[1]"}},
		{"tag empty fail", CreateTaskRequest{Title: "x", Tags: []string{""}}, []string{"tags[0]"}},
		{"tag blank fail", CreateTaskRequest{Title: "x", Tags: []string{"  "}}, []string{"tags[0]"}},
		{"due date now", CreateTaskRequest{Title: "x", DueDate: tp(time.Now())}, nil},
		{"due date past allowed", CreateTaskRequest{Title: "x", DueDate: tp(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))}, nil},
		{"due date min year", CreateTaskRequest{Title: "x", DueDate: tp(time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC))}, nil},
		{"due date max year", CreateTaskRequest{Title: "x", DueDate: tp(time.Date(2100, 12, 31, 0, 0, 0, 0, time.UTC))}, nil},
		{"due date before min year", CreateTaskRequest{Title: "x", DueDate: tp(time.Date(1969, 12, 31, 0, 0, 0, 0, time.UTC))}, []string{"due_date"}},
		{"due date after max year", CreateTaskRequest{Title: "x", DueDate: tp(time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC))}, []string{"due_date"}},
		{"due date zero", CreateTaskRequest{Title: "x", DueDate: tp(time.Time{})}, []string{"due_date"}},
		{"multiple errors", CreateTaskRequest{Title: "", Priority: "nope", Tags: []string{""}}, []string{"title", "priority", "tags[0]"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.Equal(t, tt.want, fields(t, err))
		})
	}
}

func TestUpdateTaskRequestValidate(t *testing.T) {
	tests := []struct {
		name string
		req  UpdateTaskRequest
		want []string
	}{
		{"empty request valid", UpdateTaskRequest{}, nil},
		{"title 1", UpdateTaskRequest{Title: sp("a")}, nil},
		{"title 200", UpdateTaskRequest{Title: sp(strings.Repeat("a", 200))}, nil},
		{"title empty", UpdateTaskRequest{Title: sp("")}, []string{"title"}},
		{"title 201", UpdateTaskRequest{Title: sp(strings.Repeat("a", 201))}, []string{"title"}},
		{"title whitespace", UpdateTaskRequest{Title: sp("  ")}, []string{"title"}},
		{"description empty ok", UpdateTaskRequest{Description: sp("")}, nil},
		{"description limit", UpdateTaskRequest{Description: sp(strings.Repeat("d", DescriptionMaxLength))}, nil},
		{"description over", UpdateTaskRequest{Description: sp(strings.Repeat("d", DescriptionMaxLength+1))}, []string{"description"}},
		{"valid status", UpdateTaskRequest{Status: stp(TaskStatusOnHold)}, nil},
		{"invalid status", UpdateTaskRequest{Status: stp("bogus")}, []string{"status"}},
		{"empty status", UpdateTaskRequest{Status: stp("")}, []string{"status"}},
		{"valid priority", UpdateTaskRequest{Priority: ptp(TaskPriorityCritical)}, nil},
		{"invalid priority", UpdateTaskRequest{Priority: ptp("bogus")}, []string{"priority"}},
		{"empty priority", UpdateTaskRequest{Priority: ptp("")}, []string{"priority"}},
		{"too many tags", UpdateTaskRequest{Tags: manyTags(21)}, []string{"tags"}},
		{"long tag", UpdateTaskRequest{Tags: []string{strings.Repeat("a", 51)}}, []string{"tags[0]"}},
		{"valid due date", UpdateTaskRequest{DueDate: tp(time.Now())}, nil},
		{"bad due date", UpdateTaskRequest{DueDate: tp(time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC))}, []string{"due_date"}},
		{"multiple", UpdateTaskRequest{Title: sp(""), Status: stp("x"), Priority: ptp("y")}, []string{"title", "status", "priority"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.Equal(t, tt.want, fields(t, err))
		})
	}
}

func TestUpdateTaskStatusRequestValidate(t *testing.T) {
	for _, s := range []TaskStatus{TaskStatusPending, TaskStatusInProgress, TaskStatusCompleted, TaskStatusCancelled, TaskStatusOnHold} {
		assert.NoError(t, UpdateTaskStatusRequest{Status: s}.Validate(), string(s))
	}
	for _, s := range []TaskStatus{"", "done", "COMPLETED", " pending"} {
		assert.Equal(t, []string{"status"}, fields(t, UpdateTaskStatusRequest{Status: s}.Validate()), string(s))
	}
}

func TestListTasksQueryValidate(t *testing.T) {
	tests := []struct {
		name string
		q    ListTasksQuery
		want []string
	}{
		{"defaults", ListTasksQuery{PageSize: 20}, nil},
		{"page_size 0", ListTasksQuery{PageSize: 0}, []string{"page_size"}},
		{"page_size 1", ListTasksQuery{PageSize: 1}, nil},
		{"page_size 100", ListTasksQuery{PageSize: 100}, nil},
		{"page_size 101", ListTasksQuery{PageSize: 101}, []string{"page_size"}},
		{"page_size negative", ListTasksQuery{PageSize: -5}, []string{"page_size"}},
		{"valid status", ListTasksQuery{PageSize: 1, Status: TaskStatusCompleted}, nil},
		{"invalid status", ListTasksQuery{PageSize: 1, Status: "bogus"}, []string{"status"}},
		{"valid sort", ListTasksQuery{PageSize: 1, SortOrder: SortOrderPriorityDesc}, nil},
		{"invalid sort", ListTasksQuery{PageSize: 1, SortOrder: "bogus"}, []string{"sort_order"}},
		{"all invalid", ListTasksQuery{PageSize: 0, Status: "x", SortOrder: "y"}, []string{"page_size", "status", "sort_order"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.q.Validate()
			if tt.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.Equal(t, tt.want, fields(t, err))
		})
	}
}

func TestSearchTasksQueryValidate(t *testing.T) {
	tests := []struct {
		name string
		q    SearchTasksQuery
		want []string
	}{
		{"valid", SearchTasksQuery{Query: "go", PageSize: 20}, nil},
		{"empty q", SearchTasksQuery{Query: "", PageSize: 20}, []string{"q"}},
		{"blank q", SearchTasksQuery{Query: "  ", PageSize: 20}, []string{"q"}},
		{"page_size 0", SearchTasksQuery{Query: "go", PageSize: 0}, []string{"page_size"}},
		{"page_size 1", SearchTasksQuery{Query: "go", PageSize: 1}, nil},
		{"page_size 100", SearchTasksQuery{Query: "go", PageSize: 100}, nil},
		{"page_size 101", SearchTasksQuery{Query: "go", PageSize: 101}, []string{"page_size"}},
		{"both bad", SearchTasksQuery{Query: "", PageSize: 0}, []string{"q", "page_size"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.q.Validate()
			if tt.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.Equal(t, tt.want, fields(t, err))
		})
	}
}

func TestCreateCommentRequestValidate(t *testing.T) {
	tests := []struct {
		name string
		req  CreateCommentRequest
		want []string
	}{
		{"valid", CreateCommentRequest{Author: "bob", Body: "hi"}, nil},
		{"author 1", CreateCommentRequest{Author: "a", Body: "b"}, nil},
		{"author 100", CreateCommentRequest{Author: strings.Repeat("a", 100), Body: "b"}, nil},
		{"author 101", CreateCommentRequest{Author: strings.Repeat("a", 101), Body: "b"}, []string{"author"}},
		{"author empty", CreateCommentRequest{Author: "", Body: "b"}, []string{"author"}},
		{"author blank", CreateCommentRequest{Author: "   ", Body: "b"}, []string{"author"}},
		{"body 5000", CreateCommentRequest{Author: "a", Body: strings.Repeat("b", 5000)}, nil},
		{"body 5001", CreateCommentRequest{Author: "a", Body: strings.Repeat("b", 5001)}, []string{"body"}},
		{"body empty", CreateCommentRequest{Author: "a", Body: ""}, []string{"body"}},
		{"body blank", CreateCommentRequest{Author: "a", Body: "\n\t"}, []string{"body"}},
		{"both bad", CreateCommentRequest{}, []string{"author", "body"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.Equal(t, tt.want, fields(t, err))
		})
	}
}
