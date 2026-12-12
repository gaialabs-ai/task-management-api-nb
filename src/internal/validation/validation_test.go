package validation_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/validation"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptr[T any](v T) *T { return &v }

// fields extracts field->message pairs from a validation error.
func fields(t *testing.T, err error) map[string]string {
	t.Helper()
	require.Error(t, err)
	require.True(t, errors.Is(err, apperrors.ErrValidation))
	var verr *apperrors.ValidationError
	require.True(t, errors.As(err, &verr))
	out := map[string]string{}
	for _, f := range verr.Fields {
		out[f.Field] = f.Message
	}
	return out
}

func TestCreateTaskRequest(t *testing.T) {
	future := time.Now().Add(time.Hour)
	past := time.Now().Add(-time.Hour)
	tags := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "t"
		}
		return out
	}
	tests := []struct {
		name      string
		req       models.CreateTaskRequest
		wantField string // empty means valid
		wantMsg   string
	}{
		{"valid minimal", models.CreateTaskRequest{Title: "a"}, "", ""},
		{"title empty", models.CreateTaskRequest{Title: ""}, "title", "is required"},
		{"title blank", models.CreateTaskRequest{Title: "   \t"}, "title", "between 1 and 200"},
		{"title 200", models.CreateTaskRequest{Title: strings.Repeat("a", 200)}, "", ""},
		{"title 201", models.CreateTaskRequest{Title: strings.Repeat("a", 201)}, "title", "between 1 and 200"},
		{"title 200 plus padding trimmed", models.CreateTaskRequest{Title: "  " + strings.Repeat("a", 200) + "  "}, "", ""},
		{"title 200 multibyte runes", models.CreateTaskRequest{Title: strings.Repeat("é", 200)}, "", ""},
		{"description 2000", models.CreateTaskRequest{Title: "a", Description: strings.Repeat("d", 2000)}, "", ""},
		{"description 2001", models.CreateTaskRequest{Title: "a", Description: strings.Repeat("d", 2001)}, "description", "at most 2000"},
		{"priority valid", models.CreateTaskRequest{Title: "a", Priority: "critical"}, "", ""},
		{"priority invalid", models.CreateTaskRequest{Title: "a", Priority: "urgent"}, "priority", "must be one of: low, medium, high, critical"},
		{"tags 20", models.CreateTaskRequest{Title: "a", Tags: tags(20)}, "", ""},
		{"tags 21", models.CreateTaskRequest{Title: "a", Tags: tags(21)}, "tags", "at most 20"},
		{"tag blank", models.CreateTaskRequest{Title: "a", Tags: []string{"ok", ""}}, "tags[1]", "at most 30"},
		{"tag with space", models.CreateTaskRequest{Title: "a", Tags: []string{"a b"}}, "tags[0]", "letters"},
		{"tag leading dash", models.CreateTaskRequest{Title: "a", Tags: []string{"-a"}}, "tags[0]", "letters"},
		{"tag 30", models.CreateTaskRequest{Title: "a", Tags: []string{strings.Repeat("a", 30)}}, "", ""},
		{"tag 31", models.CreateTaskRequest{Title: "a", Tags: []string{strings.Repeat("a", 31)}}, "tags[0]", "at most 30"},
		{"tag punctuation ok", models.CreateTaskRequest{Title: "a", Tags: []string{"v1.2_x-y"}}, "", ""},
		{"assigned_to 100", models.CreateTaskRequest{Title: "a", AssignedTo: ptr(strings.Repeat("u", 100))}, "", ""},
		{"assigned_to 101", models.CreateTaskRequest{Title: "a", AssignedTo: ptr(strings.Repeat("u", 101))}, "assigned_to", "at most 100"},
		{"due date future", models.CreateTaskRequest{Title: "a", DueDate: &future}, "", ""},
		{"due date past", models.CreateTaskRequest{Title: "a", DueDate: &past}, "due_date", "must not be in the past"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantField == "" {
				assert.NoError(t, err)
				return
			}
			got := fields(t, err)
			require.Contains(t, got, tt.wantField)
			assert.Contains(t, got[tt.wantField], tt.wantMsg)
		})
	}
}

func TestUpdateTaskRequest(t *testing.T) {
	future := time.Now().Add(time.Hour)
	past := time.Now().Add(-time.Hour)
	tests := []struct {
		name      string
		req       models.UpdateTaskRequest
		wantField string
	}{
		{"empty is valid", models.UpdateTaskRequest{}, ""},
		{"valid status", models.UpdateTaskRequest{Status: ptr(models.TaskStatusOnHold)}, ""},
		{"invalid status", models.UpdateTaskRequest{Status: ptr(models.TaskStatus("done"))}, "status"},
		{"empty status", models.UpdateTaskRequest{Status: ptr(models.TaskStatus(""))}, "status"},
		{"invalid priority", models.UpdateTaskRequest{Priority: ptr(models.TaskPriority("x"))}, "priority"},
		{"empty title", models.UpdateTaskRequest{Title: ptr("")}, "title"},
		{"blank title", models.UpdateTaskRequest{Title: ptr("  ")}, "title"},
		{"title 201", models.UpdateTaskRequest{Title: ptr(strings.Repeat("a", 201))}, "title"},
		{"bad tag", models.UpdateTaskRequest{Tags: []string{"bad tag"}}, "tags[0]"},
		{"empty tags ok", models.UpdateTaskRequest{Tags: []string{}}, ""},
		{"past due", models.UpdateTaskRequest{DueDate: &past}, "due_date"},
		{"future due", models.UpdateTaskRequest{DueDate: &future}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantField == "" {
				assert.NoError(t, err)
				return
			}
			assert.Contains(t, fields(t, err), tt.wantField)
		})
	}
}

func TestListTasksQuery(t *testing.T) {
	tests := []struct {
		name      string
		q         models.ListTasksQuery
		wantField string
	}{
		{"page size 0", models.ListTasksQuery{PageSize: 0}, "page_size"},
		{"page size 1", models.ListTasksQuery{PageSize: 1}, ""},
		{"page size 100", models.ListTasksQuery{PageSize: 100}, ""},
		{"page size 101", models.ListTasksQuery{PageSize: 101}, "page_size"},
		{"page size negative", models.ListTasksQuery{PageSize: -5}, "page_size"},
		{"token zero", models.ListTasksQuery{PageSize: 1, PageToken: "0"}, ""},
		{"token large", models.ListTasksQuery{PageSize: 1, PageToken: "99999"}, ""},
		{"token negative", models.ListTasksQuery{PageSize: 1, PageToken: "-1"}, "page_token"},
		{"token non numeric", models.ListTasksQuery{PageSize: 1, PageToken: "abc"}, "page_token"},
		{"token overflow", models.ListTasksQuery{PageSize: 1, PageToken: "99999999999999999999999"}, "page_token"},
		{"status invalid", models.ListTasksQuery{PageSize: 1, Status: "nope"}, "status"},
		{"status valid", models.ListTasksQuery{PageSize: 1, Status: "pending"}, ""},
		{"sort invalid", models.ListTasksQuery{PageSize: 1, SortOrder: "name_asc"}, "sort_order"},
		{"sort valid", models.ListTasksQuery{PageSize: 1, SortOrder: "priority_desc"}, ""},
		{"tags ok", models.ListTasksQuery{PageSize: 1, Tags: "a, b"}, ""},
		{"tags blank entry", models.ListTasksQuery{PageSize: 1, Tags: "a,,b"}, "tags"},
		{"tags trailing comma", models.ListTasksQuery{PageSize: 1, Tags: "a,"}, "tags"},
		{"tags only space", models.ListTasksQuery{PageSize: 1, Tags: "  "}, "tags"},
		{"assigned_to 101", models.ListTasksQuery{PageSize: 1, AssignedTo: strings.Repeat("a", 101)}, "assigned_to"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.q.Validate()
			if tt.wantField == "" {
				assert.NoError(t, err)
				return
			}
			assert.Contains(t, fields(t, err), tt.wantField)
		})
	}
}

func TestSearchStatusAndCommentRequests(t *testing.T) {
	assert.NoError(t, models.SearchTasksQuery{Query: "x", PageSize: 1}.Validate())
	assert.Contains(t, fields(t, models.SearchTasksQuery{Query: "", PageSize: 1}.Validate()), "q")
	assert.Contains(t, fields(t, models.SearchTasksQuery{Query: "   ", PageSize: 1}.Validate()), "q")
	assert.Contains(t, fields(t, models.SearchTasksQuery{Query: "x", PageSize: 101}.Validate()), "page_size")

	assert.NoError(t, models.UpdateTaskStatusRequest{Status: "completed"}.Validate())
	assert.Contains(t, fields(t, models.UpdateTaskStatusRequest{Status: "bogus"}.Validate()), "status")
	assert.Contains(t, fields(t, models.UpdateTaskStatusRequest{}.Validate()), "status")

	cc := []struct {
		name      string
		req       models.CreateCommentRequest
		wantField string
	}{
		{"ok", models.CreateCommentRequest{Author: "a", Body: "b"}, ""},
		{"author 100", models.CreateCommentRequest{Author: strings.Repeat("a", 100), Body: "b"}, ""},
		{"author 101", models.CreateCommentRequest{Author: strings.Repeat("a", 101), Body: "b"}, "author"},
		{"author empty", models.CreateCommentRequest{Body: "b"}, "author"},
		{"body 5000", models.CreateCommentRequest{Author: "a", Body: strings.Repeat("b", 5000)}, ""},
		{"body 5001", models.CreateCommentRequest{Author: "a", Body: strings.Repeat("b", 5001)}, "body"},
	}
	for _, tt := range cc {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantField == "" {
				assert.NoError(t, err)
				return
			}
			assert.Contains(t, fields(t, err), tt.wantField)
		})
	}
}

func TestMultipleErrorsReported(t *testing.T) {
	got := fields(t, models.CreateTaskRequest{Title: " ", Priority: "x"}.Validate())
	assert.Contains(t, got, "title")
	assert.Contains(t, got, "priority")
}

func TestUUID(t *testing.T) {
	tests := []struct {
		in    string
		valid bool
	}{
		{"123e4567-e89b-12d3-a456-426614174000", true},
		{"", false},
		{"not-a-uuid", false},
		{"123e4567e89b12d3a456426614174000", false},
		{"123e4567-e89b-12d3-a456-42661417400", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			err := validation.UUID("commentId", tt.in)
			if tt.valid {
				assert.NoError(t, err)
				return
			}
			assert.Contains(t, fields(t, err), "commentId")
		})
	}
}

func TestTranslatePassThrough(t *testing.T) {
	assert.NoError(t, validation.Translate(nil))
	plain := errors.New("plain")
	assert.Equal(t, plain, validation.Translate(plain))
}

func TestEnumTags(t *testing.T) {
	err := validation.Struct(models.UpdateTaskStatusRequest{Status: "bogus"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be one of: pending, in_progress, completed, cancelled, on_hold")

	err = validation.Struct(models.ListTasksQuery{PageSize: 20, SortOrder: "bogus"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be one of: created_at_asc")

	assert.NoError(t, validation.Struct(models.UpdateTaskStatusRequest{Status: models.TaskStatusOnHold}))
}
