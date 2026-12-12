package models

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strp(s string) *string { return &s }

func statusp(s TaskStatus) *TaskStatus       { return &s }
func priorityp(p TaskPriority) *TaskPriority { return &p }

func fields(t *testing.T, err error) []string {
	t.Helper()
	if err == nil {
		return nil
	}
	ve, ok := err.(ValidationErrors)
	require.True(t, ok, "expected ValidationErrors, got %T", err)
	var out []string
	for _, fe := range ve {
		assert.NotEmpty(t, fe.Message)
		out = append(out, fe.Field)
	}
	return out
}

func manyTags(n int) []string {
	tags := make([]string, n)
	for i := range tags {
		tags[i] = "t"
	}
	return tags
}

func TestValidationErrorsError(t *testing.T) {
	ve := ValidationErrors{{Field: "a", Message: "bad"}, {Field: "b", Message: "worse"}}
	assert.Equal(t, "a: bad; b: worse", ve.Error())
	assert.Nil(t, ValidationErrors(nil).OrNil())
	assert.Error(t, ve.OrNil())
}

func TestSortOrderIsValid(t *testing.T) {
	for _, o := range []SortOrder{SortOrderCreatedAtAsc, SortOrderCreatedAtDesc, SortOrderDueDateAsc,
		SortOrderDueDateDesc, SortOrderPriorityAsc, SortOrderPriorityDesc} {
		assert.True(t, o.IsValid(), o)
	}
	assert.False(t, SortOrder("").IsValid())
	assert.False(t, SortOrder("bogus").IsValid())
}

func TestEnumHelpers(t *testing.T) {
	assert.True(t, TaskStatusOnHold.IsValid())
	assert.False(t, TaskStatus("x").IsValid())
	assert.True(t, TaskPriorityCritical.IsValid())
	assert.False(t, TaskPriority("x").IsValid())
	assert.Equal(t, 1, TaskPriorityLow.GetValue())
	assert.Equal(t, 2, TaskPriorityMedium.GetValue())
	assert.Equal(t, 3, TaskPriorityHigh.GetValue())
	assert.Equal(t, 4, TaskPriorityCritical.GetValue())
	assert.Equal(t, 2, TaskPriority("").GetValue())
}

func TestCreateTaskRequestValidate(t *testing.T) {
	future := time.Now().Add(time.Hour)
	zero := time.Time{}
	tests := []struct {
		name string
		req  CreateTaskRequest
		want []string
	}{
		{"minimal valid", CreateTaskRequest{Title: "a"}, nil},
		{"full valid", CreateTaskRequest{Title: "t", Description: "d", Priority: TaskPriorityHigh, Tags: []string{"x"}, DueDate: &future}, nil},
		{"title 200 chars", CreateTaskRequest{Title: strings.Repeat("a", MaxTitleLength)}, nil},
		{"title 201 chars", CreateTaskRequest{Title: strings.Repeat("a", MaxTitleLength+1)}, []string{"title"}},
		{"empty title", CreateTaskRequest{}, []string{"title"}},
		{"whitespace title", CreateTaskRequest{Title: "   \t\n"}, []string{"title"}},
		{"description at max", CreateTaskRequest{Title: "a", Description: strings.Repeat("d", MaxDescriptionLength)}, nil},
		{"description too long", CreateTaskRequest{Title: "a", Description: strings.Repeat("d", MaxDescriptionLength+1)}, []string{"description"}},
		{"bad priority", CreateTaskRequest{Title: "a", Priority: "urgent"}, []string{"priority"}},
		{"max tags", CreateTaskRequest{Title: "a", Tags: manyTags(MaxTags)}, nil},
		{"too many tags", CreateTaskRequest{Title: "a", Tags: manyTags(MaxTags + 1)}, []string{"tags"}},
		{"tag at max length", CreateTaskRequest{Title: "a", Tags: []string{strings.Repeat("x", MaxTagLength)}}, nil},
		{"tag too long", CreateTaskRequest{Title: "a", Tags: []string{"ok", strings.Repeat("x", MaxTagLength+1)}}, []string{"tags[1]"}},
		{"blank tag", CreateTaskRequest{Title: "a", Tags: []string{" "}}, []string{"tags[0]"}},
		{"zero due date", CreateTaskRequest{Title: "a", DueDate: &zero}, []string{"due_date"}},
		{"multiple errors", CreateTaskRequest{Title: "", Priority: "z"}, []string{"title", "priority"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, fields(t, tt.req.Validate()))
		})
	}
}

func TestUpdateTaskRequestValidate(t *testing.T) {
	zero := time.Time{}
	tests := []struct {
		name string
		req  UpdateTaskRequest
		want []string
	}{
		{"empty request", UpdateTaskRequest{}, nil},
		{"valid all", UpdateTaskRequest{Title: strp("x"), Description: strp("d"), Status: statusp(TaskStatusCompleted), Priority: priorityp(TaskPriorityLow), Tags: []string{"a"}}, nil},
		{"empty title", UpdateTaskRequest{Title: strp("")}, []string{"title"}},
		{"whitespace title", UpdateTaskRequest{Title: strp("  ")}, []string{"title"}},
		{"201 title", UpdateTaskRequest{Title: strp(strings.Repeat("a", 201))}, []string{"title"}},
		{"200 title", UpdateTaskRequest{Title: strp(strings.Repeat("a", 200))}, nil},
		{"long description", UpdateTaskRequest{Description: strp(strings.Repeat("a", MaxDescriptionLength+1))}, []string{"description"}},
		{"bad status", UpdateTaskRequest{Status: statusp("nope")}, []string{"status"}},
		{"empty status", UpdateTaskRequest{Status: statusp("")}, []string{"status"}},
		{"bad priority", UpdateTaskRequest{Priority: priorityp("nope")}, []string{"priority"}},
		{"too many tags", UpdateTaskRequest{Tags: manyTags(MaxTags + 1)}, []string{"tags"}},
		{"empty tags list ok", UpdateTaskRequest{Tags: []string{}}, nil},
		{"zero due date", UpdateTaskRequest{DueDate: &zero}, []string{"due_date"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, fields(t, tt.req.Validate()))
		})
	}
}

func TestUpdateTaskStatusRequestValidate(t *testing.T) {
	tests := []struct {
		name string
		req  UpdateTaskStatusRequest
		want []string
	}{
		{"valid", UpdateTaskStatusRequest{Status: TaskStatusInProgress}, nil},
		{"missing", UpdateTaskStatusRequest{}, []string{"status"}},
		{"invalid", UpdateTaskStatusRequest{Status: "done"}, []string{"status"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, fields(t, tt.req.Validate()))
		})
	}
}

func TestListTasksQueryValidate(t *testing.T) {
	tests := []struct {
		name string
		q    ListTasksQuery
		want []string
	}{
		{"defaults", ListTasksQuery{PageSize: 20}, nil},
		{"page size 1", ListTasksQuery{PageSize: 1}, nil},
		{"page size 100", ListTasksQuery{PageSize: 100}, nil},
		{"page size 0", ListTasksQuery{PageSize: 0}, []string{"page_size"}},
		{"page size 101", ListTasksQuery{PageSize: 101}, []string{"page_size"}},
		{"page size negative", ListTasksQuery{PageSize: -5}, []string{"page_size"}},
		{"valid status+sort", ListTasksQuery{PageSize: 5, Status: TaskStatusPending, SortOrder: SortOrderPriorityDesc}, nil},
		{"bad status", ListTasksQuery{PageSize: 5, Status: "x"}, []string{"status"}},
		{"bad sort", ListTasksQuery{PageSize: 5, SortOrder: "x"}, []string{"sort_order"}},
		{"all bad", ListTasksQuery{PageSize: 0, Status: "x", SortOrder: "y"}, []string{"page_size", "status", "sort_order"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, fields(t, tt.q.Validate()))
		})
	}
}

func TestSearchTasksQueryValidate(t *testing.T) {
	tests := []struct {
		name string
		q    SearchTasksQuery
		want []string
	}{
		{"valid", SearchTasksQuery{Query: "go", PageSize: 10}, nil},
		{"empty q", SearchTasksQuery{PageSize: 10}, []string{"q"}},
		{"blank q", SearchTasksQuery{Query: "  ", PageSize: 10}, []string{"q"}},
		{"page size 0", SearchTasksQuery{Query: "go"}, []string{"page_size"}},
		{"page size 101", SearchTasksQuery{Query: "go", PageSize: 101}, []string{"page_size"}},
		{"both", SearchTasksQuery{PageSize: 500}, []string{"q", "page_size"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, fields(t, tt.q.Validate()))
		})
	}
}
