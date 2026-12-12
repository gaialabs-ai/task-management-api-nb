package services

import (
	"fmt"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newEmptyService returns a service with the sample data removed.
func newEmptyService(t *testing.T) *TaskService {
	t.Helper()
	s := NewTaskService()
	s.tasks = map[string]*models.Task{}
	return s
}

func mustCreate(t *testing.T, s *TaskService, req models.CreateTaskRequest) *models.Task {
	t.Helper()
	task, err := s.CreateTask(req)
	require.NoError(t, err)
	return task
}

func TestNewTaskServiceSampleData(t *testing.T) {
	s := NewTaskService()
	res, err := s.ListTasks(models.ListTasksQuery{PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, 2, res.TotalCount)
}

func TestCreateTask(t *testing.T) {
	s := newEmptyService(t)
	due := time.Now().Add(time.Hour)
	assignee := "alice"

	t.Run("defaults", func(t *testing.T) {
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})
		assert.NotEmpty(t, task.ID)
		assert.Equal(t, models.TaskStatusPending, task.Status)
		assert.Equal(t, models.TaskPriorityMedium, task.Priority)
		assert.Equal(t, []string{}, task.Tags)
		assert.Equal(t, "system", task.CreatedBy)
		assert.Nil(t, task.CompletedAt)
	})
	t.Run("all fields", func(t *testing.T) {
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "x", Description: "d", Priority: models.TaskPriorityCritical,
			Tags: []string{"a"}, AssignedTo: &assignee, DueDate: &due})
		assert.Equal(t, models.TaskPriorityCritical, task.Priority)
		assert.Equal(t, []string{"a"}, task.Tags)
		assert.Equal(t, &assignee, task.AssignedTo)
		assert.Equal(t, &due, task.DueDate)
		got, err := s.GetTask(task.ID)
		require.NoError(t, err)
		assert.Equal(t, task, got)
	})
	t.Run("invalid priority", func(t *testing.T) {
		_, err := s.CreateTask(models.CreateTaskRequest{Title: "x", Priority: "bad"})
		assert.ErrorContains(t, err, "invalid priority")
	})
}

func TestGetTaskNotFound(t *testing.T) {
	s := newEmptyService(t)
	_, err := s.GetTask("nope")
	assert.EqualError(t, err, "task with ID nope not found")
}

func TestUpdateTask(t *testing.T) {
	s := newEmptyService(t)
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "old", Description: "d"})
	title, desc := "new", "nd"
	prio := models.TaskPriorityHigh
	assignee := "bob"
	due := time.Now().Add(time.Hour)
	status := models.TaskStatusInProgress

	updated, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Title: &title, Description: &desc, Priority: &prio,
		Status: &status, Tags: []string{"t"}, AssignedTo: &assignee, DueDate: &due})
	require.NoError(t, err)
	assert.Equal(t, "new", updated.Title)
	assert.Equal(t, "nd", updated.Description)
	assert.Equal(t, prio, updated.Priority)
	assert.Equal(t, status, updated.Status)
	assert.Equal(t, []string{"t"}, updated.Tags)
	assert.Equal(t, &assignee, updated.AssignedTo)
	assert.Equal(t, &due, updated.DueDate)

	t.Run("partial keeps other fields", func(t *testing.T) {
		t2 := "only"
		u, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Title: &t2})
		require.NoError(t, err)
		assert.Equal(t, "only", u.Title)
		assert.Equal(t, "nd", u.Description)
		assert.Equal(t, prio, u.Priority)
	})
	t.Run("not found", func(t *testing.T) {
		_, err := s.UpdateTask("missing", models.UpdateTaskRequest{})
		assert.EqualError(t, err, "task with ID missing not found")
	})
	t.Run("invalid status", func(t *testing.T) {
		bad := models.TaskStatus("bad")
		_, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &bad})
		assert.ErrorContains(t, err, "invalid status")
	})
	t.Run("invalid priority", func(t *testing.T) {
		bad := models.TaskPriority("bad")
		_, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Priority: &bad})
		assert.ErrorContains(t, err, "invalid priority")
	})
}

func TestUpdateTaskStatusTransitions(t *testing.T) {
	s := newEmptyService(t)
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})

	u, err := s.UpdateTaskStatus(task.ID, models.TaskStatusInProgress)
	require.NoError(t, err)
	assert.Equal(t, models.TaskStatusInProgress, u.Status)
	assert.Nil(t, u.CompletedAt)

	u, err = s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	require.NotNil(t, u.CompletedAt)
	first := *u.CompletedAt

	// Completing again keeps the original CompletedAt.
	time.Sleep(2 * time.Millisecond)
	u, err = s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	assert.Equal(t, first, *u.CompletedAt)

	// Reopening does not clear CompletedAt (existing behaviour).
	u, err = s.UpdateTaskStatus(task.ID, models.TaskStatusOnHold)
	require.NoError(t, err)
	assert.Equal(t, models.TaskStatusOnHold, u.Status)

	_, err = s.UpdateTaskStatus(task.ID, "bogus")
	assert.Error(t, err)
	_, err = s.UpdateTaskStatus("missing", models.TaskStatusPending)
	assert.Error(t, err)
}

func TestDeleteTask(t *testing.T) {
	s := newEmptyService(t)
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})
	require.NoError(t, s.DeleteTask(task.ID))
	assert.Error(t, s.DeleteTask(task.ID))
	_, err := s.GetTask(task.ID)
	assert.Error(t, err)
}

func TestListTasks(t *testing.T) {
	s := newEmptyService(t)
	alice, bob := "alice", "bob"
	d1 := time.Now().Add(1 * time.Hour)
	d2 := time.Now().Add(2 * time.Hour)
	a := mustCreate(t, s, models.CreateTaskRequest{Title: "a", Priority: models.TaskPriorityLow, Tags: []string{"x", "y"}, AssignedTo: &alice, DueDate: &d2})
	time.Sleep(2 * time.Millisecond)
	b := mustCreate(t, s, models.CreateTaskRequest{Title: "b", Priority: models.TaskPriorityCritical, Tags: []string{"x"}, AssignedTo: &bob, DueDate: &d1})
	time.Sleep(2 * time.Millisecond)
	c := mustCreate(t, s, models.CreateTaskRequest{Title: "c", Priority: models.TaskPriorityMedium})
	_, err := s.UpdateTaskStatus(b.ID, models.TaskStatusCompleted)
	require.NoError(t, err)

	ids := func(r *models.ListTasksResponse) []string {
		var out []string
		for _, t := range r.Tasks {
			out = append(out, t.ID)
		}
		return out
	}

	tests := []struct {
		name  string
		query models.ListTasksQuery
		want  []string
		total int
	}{
		{"created asc", models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderCreatedAtAsc}, []string{a.ID, b.ID, c.ID}, 3},
		{"created desc", models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderCreatedAtDesc}, []string{c.ID, b.ID, a.ID}, 3},
		{"priority asc", models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderPriorityAsc}, []string{a.ID, c.ID, b.ID}, 3},
		{"priority desc", models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderPriorityDesc}, []string{b.ID, c.ID, a.ID}, 3},
		{"due asc", models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderDueDateAsc}, []string{b.ID, a.ID, c.ID}, 3},
		{"due desc", models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderDueDateDesc}, []string{a.ID, b.ID, c.ID}, 3},
		{"status filter", models.ListTasksQuery{PageSize: 10, Status: models.TaskStatusCompleted}, []string{b.ID}, 1},
		{"assigned filter", models.ListTasksQuery{PageSize: 10, AssignedTo: "alice"}, []string{a.ID}, 1},
		{"tag filter all", models.ListTasksQuery{PageSize: 10, Tags: "x, y", SortOrder: models.SortOrderCreatedAtAsc}, []string{a.ID}, 1},
		{"tag filter one", models.ListTasksQuery{PageSize: 10, Tags: "x", SortOrder: models.SortOrderCreatedAtAsc}, []string{a.ID, b.ID}, 2},
		{"tag no match", models.ListTasksQuery{PageSize: 10, Tags: "zzz"}, nil, 0},
		{"page 1", models.ListTasksQuery{PageSize: 2, SortOrder: models.SortOrderCreatedAtAsc}, []string{a.ID, b.ID}, 3},
		{"page 2", models.ListTasksQuery{PageSize: 2, PageToken: "2", SortOrder: models.SortOrderCreatedAtAsc}, []string{c.ID}, 3},
		{"token beyond end", models.ListTasksQuery{PageSize: 2, PageToken: "10"}, nil, 3},
		{"bad token ignored", models.ListTasksQuery{PageSize: 10, PageToken: "abc", SortOrder: models.SortOrderCreatedAtAsc}, []string{a.ID, b.ID, c.ID}, 3},
		{"zero page size defaults", models.ListTasksQuery{SortOrder: models.SortOrderCreatedAtAsc}, []string{a.ID, b.ID, c.ID}, 3},
		{"huge page size capped", models.ListTasksQuery{PageSize: 1000, SortOrder: models.SortOrderCreatedAtAsc}, []string{a.ID, b.ID, c.ID}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := s.ListTasks(tt.query)
			require.NoError(t, err)
			assert.Equal(t, tt.want, ids(res))
			assert.Equal(t, tt.total, res.TotalCount)
		})
	}

	t.Run("next page token", func(t *testing.T) {
		res, err := s.ListTasks(models.ListTasksQuery{PageSize: 2, SortOrder: models.SortOrderCreatedAtAsc})
		require.NoError(t, err)
		assert.Equal(t, "2", res.NextPageToken)
		res, err = s.ListTasks(models.ListTasksQuery{PageSize: 2, PageToken: "2"})
		require.NoError(t, err)
		assert.Empty(t, res.NextPageToken)
	})
}

func TestSearchTasks(t *testing.T) {
	s := newEmptyService(t)
	title := mustCreate(t, s, models.CreateTaskRequest{Title: "Deploy Server", Description: "x"})
	desc := mustCreate(t, s, models.CreateTaskRequest{Title: "other", Description: "about the server"})
	tag := mustCreate(t, s, models.CreateTaskRequest{Title: "misc", Tags: []string{"SERVER"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "unrelated"})

	res := s.SearchTasks(models.SearchTasksQuery{Query: "server", PageSize: 10})
	assert.Equal(t, 3, res.TotalCount)
	assert.Equal(t, "server", res.Query)
	require.Len(t, res.Tasks, 3)
	assert.Equal(t, title.ID, res.Tasks[0].ID)
	assert.Equal(t, desc.ID, res.Tasks[1].ID)
	assert.Equal(t, tag.ID, res.Tasks[2].ID)

	res = s.SearchTasks(models.SearchTasksQuery{Query: "server", PageSize: 2})
	assert.Len(t, res.Tasks, 2)
	assert.Equal(t, 3, res.TotalCount)

	res = s.SearchTasks(models.SearchTasksQuery{Query: "server"})
	assert.Len(t, res.Tasks, 3)

	res = s.SearchTasks(models.SearchTasksQuery{Query: "nomatch", PageSize: 5})
	assert.Empty(t, res.Tasks)
	assert.NotNil(t, res.Tasks)
	assert.Equal(t, 0, res.TotalCount)
}

func TestGetStats(t *testing.T) {
	s := newEmptyService(t)
	a := mustCreate(t, s, models.CreateTaskRequest{Title: "a", Priority: models.TaskPriorityLow})
	mustCreate(t, s, models.CreateTaskRequest{Title: "b"})
	_, err := s.UpdateTaskStatus(a.ID, models.TaskStatusCancelled)
	require.NoError(t, err)

	st := s.GetStats()
	assert.Equal(t, 2, st.Total)
	assert.Equal(t, 1, st.ByStatus[models.TaskStatusCancelled])
	assert.Equal(t, 1, st.ByStatus[models.TaskStatusPending])
	assert.Equal(t, 0, st.ByStatus[models.TaskStatusOnHold])
	assert.Equal(t, 1, st.ByPriority[models.TaskPriorityLow])
	assert.Equal(t, 1, st.ByPriority[models.TaskPriorityMedium])
	assert.Equal(t, 0, st.ByPriority[models.TaskPriorityCritical])
}

func TestTaskServiceConcurrency(t *testing.T) {
	s := newEmptyService(t)
	done := make(chan struct{})
	for i := 0; i < 10; i++ {
		go func(i int) {
			defer func() { done <- struct{}{} }()
			task, err := s.CreateTask(models.CreateTaskRequest{Title: fmt.Sprint(i)})
			if err == nil {
				_, _ = s.GetTask(task.ID)
				_, _ = s.ListTasks(models.ListTasksQuery{PageSize: 5})
			}
		}(i)
	}
	for i := 0; i < 10; i++ {
		<-done
	}
	assert.Equal(t, 10, s.GetStats().Total)
}
