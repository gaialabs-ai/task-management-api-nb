package services

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptr[T any](v T) *T { return &v }

func newSvc() *TaskService { return NewTaskServiceWithRepo(NewMemoryTaskRepository()) }

func mustCreate(t *testing.T, s *TaskService, req models.CreateTaskRequest) *models.Task {
	t.Helper()
	task, err := s.CreateTask(req)
	require.NoError(t, err)
	return task
}

func TestCreateTask(t *testing.T) {
	s := newSvc()
	tags := []string{"a", "b"}
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x", Tags: tags})
	assert.Equal(t, models.TaskPriorityMedium, task.Priority)
	assert.Equal(t, models.TaskStatusPending, task.Status)

	// Mutating the caller's slice must not affect stored data.
	tags[0] = "mutated"
	got, err := s.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, got.Tags)

	empty := mustCreate(t, s, models.CreateTaskRequest{Title: "y"})
	assert.NotNil(t, empty.Tags)

	_, err = s.CreateTask(models.CreateTaskRequest{Title: " ", Priority: "bogus"})
	assert.ErrorIs(t, err, apperrors.ErrValidation)
	_, err = s.CreateTask(models.CreateTaskRequest{Title: "z", DueDate: ptr(time.Now().Add(-time.Minute))})
	assert.ErrorIs(t, err, apperrors.ErrValidation)
}

func TestGetTask_ReturnsCopy(t *testing.T) {
	s := newSvc()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x", Tags: []string{"a"}})
	task.Title = "changed"
	task.Tags[0] = "changed"

	got, err := s.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, "x", got.Title)
	assert.Equal(t, []string{"a"}, got.Tags)

	_, err = s.GetTask("missing")
	assert.ErrorIs(t, err, apperrors.ErrNotFound)
}

func TestUpdateTask(t *testing.T) {
	s := newSvc()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x", Description: "d", Tags: []string{"a"}})

	due := time.Now().Add(time.Hour)
	updated, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{
		Title:      ptr("new"),
		Priority:   ptr(models.TaskPriorityHigh),
		Tags:       []string{"b"},
		AssignedTo: ptr("bob"),
		DueDate:    &due,
	})
	require.NoError(t, err)
	assert.Equal(t, "new", updated.Title)
	assert.Equal(t, "d", updated.Description)
	assert.Equal(t, models.TaskPriorityHigh, updated.Priority)
	assert.Equal(t, []string{"b"}, updated.Tags)
	assert.Equal(t, "bob", *updated.AssignedTo)
	assert.True(t, due.Equal(*updated.DueDate))

	_, err = s.UpdateTask("missing", models.UpdateTaskRequest{})
	assert.ErrorIs(t, err, apperrors.ErrNotFound)
}

func TestUpdateTask_InvalidDoesNotMutate(t *testing.T) {
	s := newSvc()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x", Description: "d"})

	// Valid title and description, but invalid priority: nothing may change.
	_, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{
		Title:       ptr("changed"),
		Description: ptr("changed"),
		Status:      ptr(models.TaskStatusCompleted),
		Priority:    ptr(models.TaskPriority("bogus")),
	})
	require.ErrorIs(t, err, apperrors.ErrValidation)

	got, err := s.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, "x", got.Title)
	assert.Equal(t, "d", got.Description)
	assert.Equal(t, models.TaskStatusPending, got.Status)
	assert.Nil(t, got.CompletedAt)
	assert.Equal(t, task.UpdatedAt, got.UpdatedAt)

	_, err = s.UpdateTask(task.ID, models.UpdateTaskRequest{DueDate: ptr(time.Now().Add(-time.Hour))})
	assert.ErrorIs(t, err, apperrors.ErrValidation)
}

func TestUpdateTask_CompletedAtLifecycle(t *testing.T) {
	s := newSvc()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})

	done, err := s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	require.NotNil(t, done.CompletedAt)
	first := *done.CompletedAt

	// Completing again keeps the original timestamp.
	again, err := s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	assert.True(t, first.Equal(*again.CompletedAt))

	reopened, err := s.UpdateTaskStatus(task.ID, models.TaskStatusInProgress)
	require.NoError(t, err)
	assert.Nil(t, reopened.CompletedAt)

	got, err := s.GetTask(task.ID)
	require.NoError(t, err)
	assert.Nil(t, got.CompletedAt)

	_, err = s.UpdateTaskStatus(task.ID, "bogus")
	assert.ErrorIs(t, err, apperrors.ErrValidation)
}

func TestDeleteTask(t *testing.T) {
	s := newSvc()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})
	require.NoError(t, s.DeleteTask(task.ID))
	assert.ErrorIs(t, s.DeleteTask(task.ID), apperrors.ErrNotFound)
	_, err := s.GetTask(task.ID)
	assert.ErrorIs(t, err, apperrors.ErrNotFound)
}

func seed(t *testing.T) (*TaskService, []*models.Task) {
	t.Helper()
	s := newSvc()
	far := time.Now().Add(48 * time.Hour)
	near := time.Now().Add(24 * time.Hour)
	var out []*models.Task
	for _, req := range []models.CreateTaskRequest{
		{Title: "Alpha write docs", Priority: "low", Tags: []string{"docs", "go"}, DueDate: &far},
		{Title: "Beta", Description: "fix alpha bug", Priority: "critical", Tags: []string{"go"}, AssignedTo: ptr("bob"), DueDate: &near},
		{Title: "Gamma", Priority: "high", Tags: []string{"ops"}},
		{Title: "Delta", Priority: "low"},
	} {
		out = append(out, mustCreate(t, s, req))
		time.Sleep(time.Millisecond)
	}
	_, err := s.UpdateTaskStatus(out[2].ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	return s, out
}

func titles(tasks []models.Task) []string {
	var out []string
	for _, t := range tasks {
		out = append(out, t.Title)
	}
	return out
}

func TestListTasks_SortOrders(t *testing.T) {
	s, _ := seed(t)
	tests := []struct {
		order models.SortOrder
		want  []string
	}{
		{"", []string{"Alpha write docs", "Beta", "Gamma", "Delta"}},
		{models.SortOrderCreatedAtAsc, []string{"Alpha write docs", "Beta", "Gamma", "Delta"}},
		{models.SortOrderCreatedAtDesc, []string{"Delta", "Gamma", "Beta", "Alpha write docs"}},
		{models.SortOrderDueDateAsc, []string{"Beta", "Alpha write docs", "Gamma", "Delta"}},
		{models.SortOrderDueDateDesc, []string{"Alpha write docs", "Beta", "Gamma", "Delta"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.order), func(t *testing.T) {
			res, err := s.ListTasks(models.ListTasksQuery{PageSize: 20, SortOrder: tt.order})
			require.NoError(t, err)
			assert.Equal(t, tt.want, titles(res.Tasks))
		})
	}
}

func TestListTasks_PrioritySortDeterministicTieBreak(t *testing.T) {
	s, _ := seed(t)
	for _, order := range []models.SortOrder{models.SortOrderPriorityAsc, models.SortOrderPriorityDesc} {
		first, err := s.ListTasks(models.ListTasksQuery{PageSize: 20, SortOrder: order})
		require.NoError(t, err)
		for i := 0; i < 20; i++ {
			again, err := s.ListTasks(models.ListTasksQuery{PageSize: 20, SortOrder: order})
			require.NoError(t, err)
			assert.Equal(t, first.Tasks, again.Tasks)
		}
	}
	asc, _ := s.ListTasks(models.ListTasksQuery{PageSize: 20, SortOrder: models.SortOrderPriorityAsc})
	assert.Equal(t, models.TaskPriorityLow, asc.Tasks[0].Priority)
	assert.Equal(t, models.TaskPriorityCritical, asc.Tasks[3].Priority)
	assert.Equal(t, "Alpha write docs", asc.Tasks[0].Title) // both low: tie broken by CreatedAt
	assert.Equal(t, "Delta", asc.Tasks[1].Title)
	desc, _ := s.ListTasks(models.ListTasksQuery{PageSize: 20, SortOrder: models.SortOrderPriorityDesc})
	assert.Equal(t, models.TaskPriorityCritical, desc.Tasks[0].Priority)
}

func TestListTasks_Filters(t *testing.T) {
	s, _ := seed(t)
	tests := []struct {
		name  string
		query models.ListTasksQuery
		want  []string
	}{
		{"status", models.ListTasksQuery{Status: "completed"}, []string{"Gamma"}},
		{"assigned", models.ListTasksQuery{AssignedTo: "bob"}, []string{"Beta"}},
		{"one tag", models.ListTasksQuery{Tags: "go"}, []string{"Alpha write docs", "Beta"}},
		{"all tags with spaces", models.ListTasksQuery{Tags: "go, docs"}, []string{"Alpha write docs"}},
		{"no match", models.ListTasksQuery{Tags: "nope"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.query.PageSize = 20
			res, err := s.ListTasks(tt.query)
			require.NoError(t, err)
			assert.Equal(t, tt.want, titles(res.Tasks))
			if len(tt.want) == 0 {
				assert.Nil(t, res.Tasks) // serializes as "tasks": null, as before
			}
		})
	}
}

func TestListTasks_Pagination(t *testing.T) {
	s, _ := seed(t)
	tests := []struct {
		name      string
		size      int
		token     string
		wantLen   int
		wantNext  string
		wantTotal int
	}{
		{"first page", 3, "", 3, "3", 4},
		{"second page", 3, "3", 1, "", 4},
		{"exactly at end", 3, "4", 0, "", 4},
		{"past the end", 3, "1000", 0, "", 4},
		{"huge but valid int", 1, "9223372036854775807", 0, "", 4},
		{"size one", 1, "0", 1, "1", 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := s.ListTasks(models.ListTasksQuery{PageSize: tt.size, PageToken: tt.token})
			require.NoError(t, err)
			assert.Len(t, res.Tasks, tt.wantLen)
			assert.Equal(t, tt.wantNext, res.NextPageToken)
			assert.Equal(t, tt.wantTotal, res.TotalCount)
		})
	}
}

func TestListTasks_Invalid(t *testing.T) {
	s, _ := seed(t)
	for _, q := range []models.ListTasksQuery{
		{PageSize: 20, PageToken: "-1"},
		{PageSize: 20, PageToken: "abc"},
		{PageSize: 20, Tags: "go,,docs"},
		{PageSize: 20, Status: "bogus"},
		{PageSize: 20, SortOrder: "bogus"},
		{PageSize: 0},
		{PageSize: 101},
	} {
		_, err := s.ListTasks(q)
		assert.ErrorIs(t, err, apperrors.ErrValidation, fmt.Sprintf("%+v", q))
	}
}

func TestSearchTasks(t *testing.T) {
	s, _ := seed(t)

	res, err := s.SearchTasks(models.SearchTasksQuery{Query: "  ALPHA  ", PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, "ALPHA", res.Query)
	assert.Equal(t, []string{"Alpha write docs", "Beta"}, titles(res.Tasks)) // title(3) before description(2)
	assert.Equal(t, 2, res.TotalCount)

	res, err = s.SearchTasks(models.SearchTasksQuery{Query: "go", PageSize: 1})
	require.NoError(t, err)
	assert.Len(t, res.Tasks, 1)
	assert.Equal(t, 2, res.TotalCount)

	res, err = s.SearchTasks(models.SearchTasksQuery{Query: "zzz", PageSize: 20})
	require.NoError(t, err)
	assert.Empty(t, res.Tasks)
	assert.NotNil(t, res.Tasks)

	for _, q := range []string{"", "   "} {
		_, err = s.SearchTasks(models.SearchTasksQuery{Query: q, PageSize: 20})
		assert.ErrorIs(t, err, apperrors.ErrValidation)
	}
	_, err = s.SearchTasks(models.SearchTasksQuery{Query: "x", PageSize: 101})
	assert.ErrorIs(t, err, apperrors.ErrValidation)
}

func TestGetStats(t *testing.T) {
	s, _ := seed(t)
	stats := s.GetStats()
	assert.Equal(t, 4, stats.Total)
	assert.Equal(t, 1, stats.ByStatus[models.TaskStatusCompleted])
	assert.Equal(t, 3, stats.ByStatus[models.TaskStatusPending])
	assert.Equal(t, 0, stats.ByStatus[models.TaskStatusOnHold])
	assert.Equal(t, 2, stats.ByPriority[models.TaskPriorityLow])
	assert.Len(t, stats.ByPriority, 4)
}

func TestNewTaskService_SampleData(t *testing.T) {
	s := NewTaskService()
	res, err := s.ListTasks(models.ListTasksQuery{PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, 2, res.TotalCount)
}

func TestRepository_CopySemantics(t *testing.T) {
	repo := NewMemoryTaskRepository()
	due := time.Now()
	in := models.Task{ID: "1", Tags: []string{"a"}, AssignedTo: ptr("bob"), DueDate: &due}
	require.NoError(t, repo.Save(in))
	in.Tags[0] = "x"
	*in.AssignedTo = "x"

	out, err := repo.Get("1")
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, out.Tags)
	assert.Equal(t, "bob", *out.AssignedTo)
	out.Tags[0] = "y"

	list := repo.List()
	require.Len(t, list, 1)
	assert.Equal(t, []string{"a"}, list[0].Tags)

	assert.ErrorIs(t, repo.Delete("nope"), apperrors.ErrNotFound)
	require.NoError(t, repo.Delete("1"))
}

func TestConcurrentAccess(t *testing.T) {
	s := newSvc()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			status := models.TaskStatusCompleted
			if i%2 == 0 {
				status = models.TaskStatusPending
			}
			_, _ = s.UpdateTaskStatus(task.ID, status)
			_, _ = s.ListTasks(models.ListTasksQuery{PageSize: 10})
			_, _ = s.CreateTask(models.CreateTaskRequest{Title: "n"})
			_ = s.GetStats()
		}(i)
	}
	wg.Wait()
	res, err := s.ListTasks(models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	assert.Equal(t, 21, res.TotalCount)
}

func TestErrorsAreWrapped(t *testing.T) {
	_, err := newSvc().GetTask("x")
	var verr *apperrors.ValidationError
	assert.False(t, errors.As(err, &verr))
	assert.ErrorIs(t, err, apperrors.ErrNotFound)
}
