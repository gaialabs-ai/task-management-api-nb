package services

import (
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptr[T any](v T) *T { return &v }

func mustCreate(t *testing.T, s *TaskService, req models.CreateTaskRequest) *models.Task {
	t.Helper()
	task, err := s.CreateTask(req)
	require.NoError(t, err)
	return task
}

func TestNewTaskService_SeedsSampleData(t *testing.T) {
	resp, err := NewTaskService().ListTasks(models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	assert.Equal(t, 2, resp.TotalCount)
	assert.Equal(t, 0, mustList(t, NewTaskServiceEmpty(), models.ListTasksQuery{}).TotalCount)
}

func mustList(t *testing.T, s *TaskService, q models.ListTasksQuery) *models.ListTasksResponse {
	t.Helper()
	resp, err := s.ListTasks(q)
	require.NoError(t, err)
	return resp
}

func TestTaskService_CreateDefaultsAndValidation(t *testing.T) {
	s := NewTaskServiceEmpty()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})
	assert.NotEmpty(t, task.ID)
	assert.Equal(t, models.TaskStatusPending, task.Status)
	assert.Equal(t, models.TaskPriorityMedium, task.Priority)
	assert.Equal(t, []string{}, task.Tags)
	assert.Equal(t, "system", task.CreatedBy)
	assert.Equal(t, task.CreatedAt, task.UpdatedAt)

	tests := []struct {
		name  string
		req   models.CreateTaskRequest
		field string
	}{
		{"blank title", models.CreateTaskRequest{Title: "  "}, "title"},
		{"empty title", models.CreateTaskRequest{}, "title"},
		{"long title", models.CreateTaskRequest{Title: string(make([]rune, 201))}, "title"},
		{"bad priority", models.CreateTaskRequest{Title: "x", Priority: "urgent"}, "priority"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.CreateTask(tc.req)
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrValidation)
			assert.NotErrorIs(t, err, ErrNotFound)
			var ve *ValidationError
			require.ErrorAs(t, err, &ve)
			assert.Equal(t, tc.field, ve.Field)
			assert.Contains(t, err.Error(), tc.field)
		})
	}
	// title of exactly 200 characters is fine
	long := make([]byte, 200)
	for i := range long {
		long[i] = 'a'
	}
	mustCreate(t, s, models.CreateTaskRequest{Title: string(long)})
}

func TestTaskService_GetAndDelete(t *testing.T) {
	s := NewTaskServiceEmpty()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})

	got, err := s.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, task.ID, got.ID)

	_, err = s.GetTask("missing")
	assert.ErrorIs(t, err, ErrNotFound)
	var nf *NotFoundError
	require.ErrorAs(t, err, &nf)
	assert.Equal(t, "task", nf.Resource)
	assert.Equal(t, "missing", nf.ID)
	assert.EqualError(t, err, "task with ID missing not found")

	require.NoError(t, s.DeleteTask(task.ID))
	assert.ErrorIs(t, s.DeleteTask(task.ID), ErrNotFound)
	_, err = s.GetTask(task.ID)
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestTaskService_UpdateFields(t *testing.T) {
	s := NewTaskServiceEmpty()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "old", Tags: []string{"a"}})
	created := task.UpdatedAt
	due := time.Now().Add(time.Hour)

	time.Sleep(2 * time.Millisecond)
	got, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{
		Title: ptr("new"), Description: ptr("desc"), Priority: ptr(models.TaskPriorityCritical),
		Tags: []string{"b", "c"}, AssignedTo: ptr("bob"), DueDate: &due,
	})
	require.NoError(t, err)
	assert.Equal(t, "new", got.Title)
	assert.Equal(t, "desc", got.Description)
	assert.Equal(t, models.TaskPriorityCritical, got.Priority)
	assert.Equal(t, []string{"b", "c"}, got.Tags)
	assert.Equal(t, "bob", *got.AssignedTo)
	assert.Equal(t, due, *got.DueDate)
	assert.True(t, got.UpdatedAt.After(created))

	// empty update leaves fields untouched
	got, err = s.UpdateTask(task.ID, models.UpdateTaskRequest{})
	require.NoError(t, err)
	assert.Equal(t, "new", got.Title)
}

func TestTaskService_UpdateErrorsDoNotMutate(t *testing.T) {
	s := NewTaskServiceEmpty()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "keep"})

	for name, req := range map[string]models.UpdateTaskRequest{
		"bad status":   {Title: ptr("changed"), Status: ptr(models.TaskStatus("bogus"))},
		"bad priority": {Title: ptr("changed"), Priority: ptr(models.TaskPriority("bogus"))},
		"blank title":  {Title: ptr(" ")},
		"long title":   {Title: ptr(string(make([]rune, 201)))},
	} {
		_, err := s.UpdateTask(task.ID, req)
		assert.ErrorIs(t, err, ErrValidation, name)
	}
	got, _ := s.GetTask(task.ID)
	assert.Equal(t, "keep", got.Title)

	_, err := s.UpdateTask("missing", models.UpdateTaskRequest{})
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = s.UpdateTaskStatus("missing", models.TaskStatusCompleted)
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestTaskService_CompletedAtTransitions(t *testing.T) {
	s := NewTaskServiceEmpty()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})
	assert.Nil(t, task.CompletedAt)

	got, err := s.UpdateTaskStatus(task.ID, models.TaskStatusInProgress)
	require.NoError(t, err)
	assert.Nil(t, got.CompletedAt)

	got, err = s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	require.NotNil(t, got.CompletedAt)
	first := *got.CompletedAt

	// completing again does not reset the timestamp
	time.Sleep(2 * time.Millisecond)
	got, err = s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	assert.Equal(t, first, *got.CompletedAt)

	// moving away keeps the previously recorded timestamp (current behavior)
	got, err = s.UpdateTaskStatus(task.ID, models.TaskStatusOnHold)
	require.NoError(t, err)
	assert.Equal(t, models.TaskStatusOnHold, got.Status)
	require.NotNil(t, got.CompletedAt)
	assert.Equal(t, first, *got.CompletedAt)

	_, err = s.UpdateTaskStatus(task.ID, "bogus")
	assert.ErrorIs(t, err, ErrValidation)
}

func seedFilterData(t *testing.T) *TaskService {
	s := NewTaskServiceEmpty()
	mustCreate(t, s, models.CreateTaskRequest{Title: "t1", Priority: models.TaskPriorityLow, Tags: []string{"a", "b"}, AssignedTo: ptr("ann")})
	time.Sleep(time.Millisecond)
	mustCreate(t, s, models.CreateTaskRequest{Title: "t2", Priority: models.TaskPriorityHigh, Tags: []string{"b"}, AssignedTo: ptr("bob")})
	time.Sleep(time.Millisecond)
	mustCreate(t, s, models.CreateTaskRequest{Title: "t3", Priority: models.TaskPriorityCritical, Tags: []string{"c"}})
	return s
}

func titles(r *models.ListTasksResponse) []string {
	var out []string
	for _, t := range r.Tasks {
		out = append(out, t.Title)
	}
	return out
}

func TestTaskService_Filtering(t *testing.T) {
	s := seedFilterData(t)
	all := mustList(t, s, models.ListTasksQuery{})
	var t2 models.Task
	for _, tk := range all.Tasks {
		if tk.Title == "t2" {
			t2 = tk
		}
	}
	_, err := s.UpdateTaskStatus(t2.ID, models.TaskStatusCompleted)
	require.NoError(t, err)

	tests := []struct {
		name  string
		query models.ListTasksQuery
		want  []string
	}{
		{"no filter", models.ListTasksQuery{SortOrder: models.SortOrderCreatedAtAsc}, []string{"t1", "t2", "t3"}},
		{"status", models.ListTasksQuery{Status: models.TaskStatusCompleted}, []string{"t2"}},
		{"status none", models.ListTasksQuery{Status: models.TaskStatusOnHold}, nil},
		{"assignee", models.ListTasksQuery{AssignedTo: "ann"}, []string{"t1"}},
		{"assignee none", models.ListTasksQuery{AssignedTo: "zed"}, nil},
		{"one tag", models.ListTasksQuery{Tags: "b", SortOrder: models.SortOrderCreatedAtAsc}, []string{"t1", "t2"}},
		{"all tags", models.ListTasksQuery{Tags: "a, b"}, []string{"t1"}},
		{"missing tag", models.ListTasksQuery{Tags: "a,zzz"}, nil},
		{"combined", models.ListTasksQuery{Tags: "b", Status: models.TaskStatusPending}, []string{"t1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, titles(mustList(t, s, tc.query)))
		})
	}
}

func TestTaskService_Sorting(t *testing.T) {
	s := NewTaskServiceEmpty()
	d1 := time.Now().Add(1 * time.Hour)
	d2 := time.Now().Add(2 * time.Hour)
	mustCreate(t, s, models.CreateTaskRequest{Title: "a", Priority: models.TaskPriorityMedium, DueDate: &d2})
	time.Sleep(time.Millisecond)
	mustCreate(t, s, models.CreateTaskRequest{Title: "b", Priority: models.TaskPriorityCritical, DueDate: &d1})
	time.Sleep(time.Millisecond)
	mustCreate(t, s, models.CreateTaskRequest{Title: "c", Priority: models.TaskPriorityLow})

	tests := []struct {
		order models.SortOrder
		want  []string
	}{
		{models.SortOrderCreatedAtAsc, []string{"a", "b", "c"}},
		{models.SortOrderCreatedAtDesc, []string{"c", "b", "a"}},
		{models.SortOrderPriorityAsc, []string{"c", "a", "b"}},
		{models.SortOrderPriorityDesc, []string{"b", "a", "c"}},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, titles(mustList(t, s, models.ListTasksQuery{SortOrder: tc.order})), string(tc.order))
	}
	// due date sorts: tasks with due dates are ordered, undated task is last
	asc := titles(mustList(t, s, models.ListTasksQuery{SortOrder: models.SortOrderDueDateAsc}))
	assert.Equal(t, []string{"b", "a"}, asc[:2])
	assert.Equal(t, "c", asc[2])
	desc := titles(mustList(t, s, models.ListTasksQuery{SortOrder: models.SortOrderDueDateDesc}))
	assert.Equal(t, []string{"a", "b"}, desc[:2])
	assert.Equal(t, "c", desc[2])
}

func TestTaskService_Pagination(t *testing.T) {
	s := NewTaskServiceEmpty()
	for i := 0; i < 5; i++ {
		mustCreate(t, s, models.CreateTaskRequest{Title: fmt.Sprintf("t%d", i)})
		time.Sleep(time.Millisecond)
	}
	q := models.ListTasksQuery{PageSize: 2, SortOrder: models.SortOrderCreatedAtAsc}

	p1 := mustList(t, s, q)
	assert.Equal(t, []string{"t0", "t1"}, titles(p1))
	assert.Equal(t, "2", p1.NextPageToken)
	assert.Equal(t, 5, p1.TotalCount)

	q.PageToken = p1.NextPageToken
	p2 := mustList(t, s, q)
	assert.Equal(t, []string{"t2", "t3"}, titles(p2))
	assert.Equal(t, "4", p2.NextPageToken)

	q.PageToken = p2.NextPageToken
	p3 := mustList(t, s, q)
	assert.Equal(t, []string{"t4"}, titles(p3))
	assert.Empty(t, p3.NextPageToken)

	// token beyond the end yields an empty page
	q.PageToken = "50"
	p4 := mustList(t, s, q)
	assert.Empty(t, p4.Tasks)
	assert.Equal(t, 5, p4.TotalCount)

	// default and clamped page sizes
	assert.Len(t, mustList(t, s, models.ListTasksQuery{}).Tasks, 5)
	assert.Len(t, mustList(t, s, models.ListTasksQuery{PageSize: -3}).Tasks, 5)
	assert.Len(t, mustList(t, s, models.ListTasksQuery{PageSize: 1000}).Tasks, 5)
	assert.Equal(t, "1", mustList(t, s, models.ListTasksQuery{PageSize: 1}).NextPageToken)
}

func TestTaskService_ListValidation(t *testing.T) {
	s := NewTaskServiceEmpty()
	for name, q := range map[string]models.ListTasksQuery{
		"negative token": {PageToken: "-1"},
		"text token":     {PageToken: "abc"},
		"bad status":     {Status: "bogus"},
		"bad sort":       {SortOrder: "bogus"},
	} {
		_, err := s.ListTasks(q)
		assert.ErrorIs(t, err, ErrValidation, name)
	}
}

func TestTaskService_Stats(t *testing.T) {
	s := NewTaskServiceEmpty()
	empty := s.GetStats()
	assert.Equal(t, 0, empty.Total)
	assert.Len(t, empty.ByStatus, 5)
	assert.Len(t, empty.ByPriority, 4)

	a := mustCreate(t, s, models.CreateTaskRequest{Title: "a", Priority: models.TaskPriorityHigh})
	mustCreate(t, s, models.CreateTaskRequest{Title: "b", Priority: models.TaskPriorityHigh})
	mustCreate(t, s, models.CreateTaskRequest{Title: "c"})
	_, err := s.UpdateTaskStatus(a.ID, models.TaskStatusCancelled)
	require.NoError(t, err)

	st := s.GetStats()
	assert.Equal(t, 3, st.Total)
	assert.Equal(t, 2, st.ByStatus[models.TaskStatusPending])
	assert.Equal(t, 1, st.ByStatus[models.TaskStatusCancelled])
	assert.Equal(t, 0, st.ByStatus[models.TaskStatusCompleted])
	assert.Equal(t, 2, st.ByPriority[models.TaskPriorityHigh])
	assert.Equal(t, 1, st.ByPriority[models.TaskPriorityMedium])
}

func TestTaskService_Search(t *testing.T) {
	s := NewTaskServiceEmpty()
	mustCreate(t, s, models.CreateTaskRequest{Title: "Deploy", Description: "release the thing", Tags: []string{"ops"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Plan", Description: "DEPLOY steps"})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Other", Tags: []string{"deploy-tools"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Unrelated"})

	r := s.SearchTasks(models.SearchTasksQuery{Query: "deploy", PageSize: 20})
	assert.Equal(t, 3, r.TotalCount)
	assert.Equal(t, "deploy", r.Query)
	require.Len(t, r.Tasks, 3)
	// ranked: title (3) > description (2) > tag (1)
	assert.Equal(t, []string{"Deploy", "Plan", "Other"}, []string{r.Tasks[0].Title, r.Tasks[1].Title, r.Tasks[2].Title})

	assert.Len(t, s.SearchTasks(models.SearchTasksQuery{Query: "DEPLOY", PageSize: 1}).Tasks, 1)
	assert.Equal(t, 3, s.SearchTasks(models.SearchTasksQuery{Query: "deploy", PageSize: 1}).TotalCount)
	assert.Len(t, s.SearchTasks(models.SearchTasksQuery{Query: "deploy"}).Tasks, 3) // default limit
	none := s.SearchTasks(models.SearchTasksQuery{Query: "zzz"})
	assert.Equal(t, 0, none.TotalCount)
	assert.NotNil(t, none.Tasks)
	assert.Empty(t, none.Tasks)
}

func TestTaskService_ConcurrentAccess(t *testing.T) {
	s := NewTaskServiceEmpty()
	cs := NewCommentService(s)
	base := mustCreate(t, s, models.CreateTaskRequest{Title: "base"})

	const workers, iterations = 8, 25
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				task, err := s.CreateTask(models.CreateTaskRequest{Title: "w" + strconv.Itoa(w), Tags: []string{"x"}})
				assert.NoError(t, err)
				_, err = s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
				assert.NoError(t, err)
				_, _ = s.GetTask(task.ID)
				_, _ = s.ListTasks(models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderPriorityDesc})
				s.GetStats()
				s.SearchTasks(models.SearchTasksQuery{Query: "w"})
				c, err := cs.AddComment(base.ID, models.CreateCommentRequest{Author: "a", Body: "b"})
				assert.NoError(t, err)
				_, _ = cs.ListComments(base.ID)
				assert.NoError(t, cs.DeleteComment(base.ID, c.ID))
				if i%2 == 0 {
					assert.NoError(t, s.DeleteTask(task.ID))
				}
			}
		}(w)
	}
	wg.Wait()

	// 1 base task + the odd iterations of each worker survive
	remaining := 1 + workers*(iterations/2)
	assert.Equal(t, remaining, s.GetStats().Total)
	list, err := cs.ListComments(base.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, list.Total)
}
