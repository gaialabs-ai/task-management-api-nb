package models

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strPtr(s string) *string { return &s }

func repeat(n int) string { return strings.Repeat("a", n) }

func fieldsOf(t *testing.T, err error) []string {
	t.Helper()
	var ve ValidationErrors
	require.ErrorAs(t, err, &ve)
	out := make([]string, 0, len(ve))
	for _, fe := range ve {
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

func TestCreateTaskRequestValidate(t *testing.T) {
	zero := time.Time{}
	now := time.Now()
	tests := []struct {
		name       string
		req        CreateTaskRequest
		wantFields []string
	}{
		{"valid minimal", CreateTaskRequest{Title: "ok"}, nil},
		{"title empty", CreateTaskRequest{Title: ""}, []string{"title"}},
		{"title 1 char", CreateTaskRequest{Title: "a"}, nil},
		{"title 200 chars", CreateTaskRequest{Title: repeat(200)}, nil},
		{"title 201 chars", CreateTaskRequest{Title: repeat(201)}, []string{"title"}},
		{"title whitespace only", CreateTaskRequest{Title: "  \t\n "}, []string{"title"}},
		{"title 200 multibyte runes", CreateTaskRequest{Title: strings.Repeat("é", 200)}, nil},
		{"title 201 multibyte runes", CreateTaskRequest{Title: strings.Repeat("é", 201)}, []string{"title"}},
		{"description at limit", CreateTaskRequest{Title: "t", Description: repeat(DescriptionMaxLength)}, nil},
		{"description over limit", CreateTaskRequest{Title: "t", Description: repeat(DescriptionMaxLength + 1)}, []string{"description"}},
		{"priority empty ok", CreateTaskRequest{Title: "t", Priority: ""}, nil},
		{"priority valid", CreateTaskRequest{Title: "t", Priority: TaskPriorityCritical}, nil},
		{"priority invalid", CreateTaskRequest{Title: "t", Priority: "urgent"}, []string{"priority"}},
		{"tags nil", CreateTaskRequest{Title: "t", Tags: nil}, nil},
		{"tags max count", CreateTaskRequest{Title: "t", Tags: manyTags(MaxTags)}, nil},
		{"tags over count", CreateTaskRequest{Title: "t", Tags: manyTags(MaxTags + 1)}, []string{"tags"}},
		{"tag max length", CreateTaskRequest{Title: "t", Tags: []string{repeat(TagMaxLength)}}, nil},
		{"tag over length", CreateTaskRequest{Title: "t", Tags: []string{"ok", repeat(TagMaxLength + 1)}}, []string{"tags[1]"}},
		{"tag blank", CreateTaskRequest{Title: "t", Tags: []string{""}}, []string{"tags[0]"}},
		{"tag whitespace", CreateTaskRequest{Title: "t", Tags: []string{"a", "  "}}, []string{"tags[1]"}},
		{"due date zero", CreateTaskRequest{Title: "t", DueDate: &zero}, []string{"due_date"}},
		{"due date set", CreateTaskRequest{Title: "t", DueDate: &now}, nil},
		{"multiple errors", CreateTaskRequest{Title: "", Priority: "x", Tags: []string{""}},
			[]string{"title", "priority", "tags[0]"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantFields == nil {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.wantFields, fieldsOf(t, err))
		})
	}
}

func TestUpdateTaskRequestValidate(t *testing.T) {
	zero := time.Time{}
	badStatus := TaskStatus("done")
	okStatus := TaskStatusOnHold
	badPrio := TaskPriority("urgent")
	okPrio := TaskPriorityLow
	tests := []struct {
		name       string
		req        UpdateTaskRequest
		wantFields []string
	}{
		{"empty request (partial) valid", UpdateTaskRequest{}, nil},
		{"only title", UpdateTaskRequest{Title: strPtr("new")}, nil},
		{"only description", UpdateTaskRequest{Description: strPtr("")}, nil},
		{"title empty pointer", UpdateTaskRequest{Title: strPtr("")}, []string{"title"}},
		{"title whitespace", UpdateTaskRequest{Title: strPtr("   ")}, []string{"title"}},
		{"title 200", UpdateTaskRequest{Title: strPtr(repeat(200))}, nil},
		{"title 201", UpdateTaskRequest{Title: strPtr(repeat(201))}, []string{"title"}},
		{"description over", UpdateTaskRequest{Description: strPtr(repeat(DescriptionMaxLength + 1))}, []string{"description"}},
		{"status valid", UpdateTaskRequest{Status: &okStatus}, nil},
		{"status invalid", UpdateTaskRequest{Status: &badStatus}, []string{"status"}},
		{"priority valid", UpdateTaskRequest{Priority: &okPrio}, nil},
		{"priority invalid", UpdateTaskRequest{Priority: &badPrio}, []string{"priority"}},
		{"tags over", UpdateTaskRequest{Tags: manyTags(MaxTags + 1)}, []string{"tags"}},
		{"tag blank", UpdateTaskRequest{Tags: []string{" "}}, []string{"tags[0]"}},
		{"due date zero", UpdateTaskRequest{DueDate: &zero}, []string{"due_date"}},
		{"assigned_to only", UpdateTaskRequest{AssignedTo: strPtr("bob")}, nil},
		{"many errors", UpdateTaskRequest{Title: strPtr(""), Status: &badStatus, Priority: &badPrio},
			[]string{"title", "status", "priority"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantFields == nil {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.wantFields, fieldsOf(t, err))
		})
	}
}

func TestUpdateTaskStatusRequestValidate(t *testing.T) {
	tests := []struct {
		name    string
		status  TaskStatus
		wantErr bool
	}{
		{"pending", TaskStatusPending, false},
		{"in_progress", TaskStatusInProgress, false},
		{"completed", TaskStatusCompleted, false},
		{"cancelled", TaskStatusCancelled, false},
		{"on_hold", TaskStatusOnHold, false},
		{"empty", "", true},
		{"unknown", "nope", true},
		{"wrong case", "Pending", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := UpdateTaskStatusRequest{Status: tt.status}.Validate()
			if tt.wantErr {
				require.Error(t, err)
				assert.Equal(t, []string{"status"}, fieldsOf(t, err))
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestListTasksQueryValidate(t *testing.T) {
	tests := []struct {
		name       string
		q          ListTasksQuery
		wantFields []string
	}{
		{"defaults", ListTasksQuery{PageSize: 20}, nil},
		{"page_size 0", ListTasksQuery{PageSize: 0}, []string{"page_size"}},
		{"page_size 1", ListTasksQuery{PageSize: 1}, nil},
		{"page_size 100", ListTasksQuery{PageSize: 100}, nil},
		{"page_size 101", ListTasksQuery{PageSize: 101}, []string{"page_size"}},
		{"page_size negative", ListTasksQuery{PageSize: -1}, []string{"page_size"}},
		{"valid status", ListTasksQuery{PageSize: 5, Status: TaskStatusCompleted}, nil},
		{"invalid status", ListTasksQuery{PageSize: 5, Status: "bogus"}, []string{"status"}},
		{"valid sort", ListTasksQuery{PageSize: 5, SortOrder: SortOrderPriorityDesc}, nil},
		{"invalid sort", ListTasksQuery{PageSize: 5, SortOrder: "random"}, []string{"sort_order"}},
		{"all invalid", ListTasksQuery{PageSize: 0, Status: "x", SortOrder: "y"},
			[]string{"page_size", "status", "sort_order"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.q.Validate()
			if tt.wantFields == nil {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.wantFields, fieldsOf(t, err))
		})
	}
}

func TestSearchTasksQueryValidate(t *testing.T) {
	tests := []struct {
		name       string
		q          SearchTasksQuery
		wantFields []string
	}{
		{"valid", SearchTasksQuery{Query: "go", PageSize: 20}, nil},
		{"blank q", SearchTasksQuery{Query: "", PageSize: 20}, []string{"q"}},
		{"whitespace q", SearchTasksQuery{Query: "  ", PageSize: 20}, []string{"q"}},
		{"page_size 0", SearchTasksQuery{Query: "go", PageSize: 0}, []string{"page_size"}},
		{"page_size 1", SearchTasksQuery{Query: "go", PageSize: 1}, nil},
		{"page_size 100", SearchTasksQuery{Query: "go", PageSize: 100}, nil},
		{"page_size 101", SearchTasksQuery{Query: "go", PageSize: 101}, []string{"page_size"}},
		{"both invalid", SearchTasksQuery{Query: "", PageSize: 101}, []string{"q", "page_size"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.q.Validate()
			if tt.wantFields == nil {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.wantFields, fieldsOf(t, err))
		})
	}
}

func TestCreateCommentRequestValidate(t *testing.T) {
	tests := []struct {
		name       string
		req        CreateCommentRequest
		wantFields []string
	}{
		{"valid", CreateCommentRequest{Author: "a", Body: "b"}, nil},
		{"author empty", CreateCommentRequest{Author: "", Body: "b"}, []string{"author"}},
		{"author whitespace", CreateCommentRequest{Author: "  ", Body: "b"}, []string{"author"}},
		{"author 100", CreateCommentRequest{Author: repeat(100), Body: "b"}, nil},
		{"author 101", CreateCommentRequest{Author: repeat(101), Body: "b"}, []string{"author"}},
		{"body empty", CreateCommentRequest{Author: "a", Body: ""}, []string{"body"}},
		{"body whitespace", CreateCommentRequest{Author: "a", Body: "\n\t"}, []string{"body"}},
		{"body 5000", CreateCommentRequest{Author: "a", Body: repeat(5000)}, nil},
		{"body 5001", CreateCommentRequest{Author: "a", Body: repeat(5001)}, []string{"body"}},
		{"both invalid", CreateCommentRequest{}, []string{"author", "body"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantFields == nil {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.wantFields, fieldsOf(t, err))
		})
	}
}

func TestEnumIsValid(t *testing.T) {
	for _, s := range []TaskStatus{TaskStatusPending, TaskStatusInProgress, TaskStatusCompleted, TaskStatusCancelled, TaskStatusOnHold} {
		assert.True(t, s.IsValid(), s)
	}
	for _, s := range []TaskStatus{"", "done", "PENDING"} {
		assert.False(t, s.IsValid(), s)
	}
	for _, p := range []TaskPriority{TaskPriorityLow, TaskPriorityMedium, TaskPriorityHigh, TaskPriorityCritical} {
		assert.True(t, p.IsValid(), p)
	}
	for _, p := range []TaskPriority{"", "urgent", "LOW"} {
		assert.False(t, p.IsValid(), p)
	}
	for _, o := range []SortOrder{SortOrderCreatedAtAsc, SortOrderCreatedAtDesc, SortOrderDueDateAsc, SortOrderDueDateDesc, SortOrderPriorityAsc, SortOrderPriorityDesc} {
		assert.True(t, o.IsValid(), o)
	}
	for _, o := range []SortOrder{"", "title_asc", "CREATED_AT_ASC"} {
		assert.False(t, o.IsValid(), o)
	}
}

func TestPriorityGetValue(t *testing.T) {
	assert.Equal(t, 1, TaskPriorityLow.GetValue())
	assert.Equal(t, 2, TaskPriorityMedium.GetValue())
	assert.Equal(t, 3, TaskPriorityHigh.GetValue())
	assert.Equal(t, 4, TaskPriorityCritical.GetValue())
	assert.Equal(t, 2, TaskPriority("weird").GetValue())
}

func TestValidationErrors(t *testing.T) {
	var empty ValidationErrors
	assert.Equal(t, "", empty.Error())
	assert.NoError(t, empty.orNil())

	var ve ValidationErrors
	ve.add("title", "bad %s", "title")
	assert.Equal(t, "title: bad title", ve.Error())
	ve.add("tags[0]", "blank")
	assert.Equal(t, "title: bad title; tags[0]: blank", ve.Error())
	assert.Len(t, ve, 2)
	assert.Equal(t, FieldError{Field: "title", Message: "bad title"}, ve[0])
	assert.Error(t, ve.orNil())
}
