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

// newEmptyService returns a service without the sample data.
func newEmptyService() *TaskService {
	return &TaskService{tasks: make(map[string]*models.Task)}
}

func sp(s string) *string { return &s }

func mustCreate(t *testing.T, s *TaskService, req models.CreateTaskRequest) *models.Task {
	t.Helper()
	task, err := s.CreateTask(req)
	require.NoError(t, err)
	return task
}

func titles(tasks []models.Task) []string {
	out := make([]string, len(tasks))
	for i, tk := range tasks {
		out[i] = tk.Title
	}
	return out
}

func TestNewTaskServiceSampleData(t *testing.T) {
	s := NewTaskService()
	res, err := s.ListTasks(models.ListTasksQuery{PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, 2, res.TotalCount)
}

func TestCreateTask(t *testing.T) {
	s := newEmptyService()

	t.Run("defaults", func(t *testing.T) {
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "A"})
		assert.NotEmpty(t, task.ID)
		assert.Equal(t, models.TaskStatusPending, task.Status)
		assert.Equal(t, models.TaskPriorityMedium, task.Priority)
		assert.Equal(t, "system", task.CreatedBy)
		assert.Equal(t, []string{}, task.Tags)
		assert.NotNil(t, task.Tags)
		assert.False(t, task.CreatedAt.IsZero())
		assert.Equal(t, task.CreatedAt, task.UpdatedAt)
		assert.Nil(t, task.CompletedAt)
	})

	t.Run("all fields", func(t *testing.T) {
		due := time.Now().Add(time.Hour)
		task := mustCreate(t, s, models.CreateTaskRequest{
			Title: "B", Description: "d", Priority: models.TaskPriorityCritical,
			Tags: []string{"x", "y"}, AssignedTo: sp("bob"), DueDate: &due,
		})
		assert.Equal(t, "d", task.Description)
		assert.Equal(t, models.TaskPriorityCritical, task.Priority)
		assert.Equal(t, []string{"x", "y"}, task.Tags)
		assert.Equal(t, "bob", *task.AssignedTo)
		assert.Equal(t, due, *task.DueDate)
		got, err := s.GetTask(task.ID)
		require.NoError(t, err)
		assert.Same(t, task, got)
	})

	t.Run("invalid priority", func(t *testing.T) {
		before := len(s.tasks)
		task, err := s.CreateTask(models.CreateTaskRequest{Title: "C", Priority: "urgent"})
		assert.Nil(t, task)
		assert.EqualError(t, err, "invalid priority: urgent")
		assert.Len(t, s.tasks, before)
	})

	t.Run("unique ids", func(t *testing.T) {
		a := mustCreate(t, s, models.CreateTaskRequest{Title: "u1"})
		b := mustCreate(t, s, models.CreateTaskRequest{Title: "u2"})
		assert.NotEqual(t, a.ID, b.ID)
	})
}

func TestGetTask(t *testing.T) {
	s := newEmptyService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "A"})
	got, err := s.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, "A", got.Title)

	got, err = s.GetTask("missing")
	assert.Nil(t, got)
	assert.EqualError(t, err, "task with ID missing not found")
}

func TestUpdateTask(t *testing.T) {
	t.Run("partial update leaves other fields", func(t *testing.T) {
		s := newEmptyService()
		task := mustCreate(t, s, models.CreateTaskRequest{
			Title: "Old", Description: "desc", Priority: models.TaskPriorityHigh,
			Tags: []string{"a"}, AssignedTo: sp("amy"),
		})
		created := task.CreatedAt
		time.Sleep(time.Millisecond)
		updated, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Title: sp("New")})
		require.NoError(t, err)
		assert.Equal(t, "New", updated.Title)
		assert.Equal(t, "desc", updated.Description)
		assert.Equal(t, models.TaskPriorityHigh, updated.Priority)
		assert.Equal(t, models.TaskStatusPending, updated.Status)
		assert.Equal(t, []string{"a"}, updated.Tags)
		assert.Equal(t, "amy", *updated.AssignedTo)
		assert.Equal(t, created, updated.CreatedAt)
		assert.True(t, updated.UpdatedAt.After(created))
		assert.Nil(t, updated.CompletedAt)
	})

	t.Run("all fields", func(t *testing.T) {
		s := newEmptyService()
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "T"})
		st := models.TaskStatusInProgress
		pr := models.TaskPriorityLow
		due := time.Now().Add(24 * time.Hour)
		updated, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{
			Title: sp("N"), Description: sp("D"), Status: &st, Priority: &pr,
			Tags: []string{"q"}, AssignedTo: sp("zed"), DueDate: &due,
		})
		require.NoError(t, err)
		assert.Equal(t, "N", updated.Title)
		assert.Equal(t, "D", updated.Description)
		assert.Equal(t, st, updated.Status)
		assert.Equal(t, pr, updated.Priority)
		assert.Equal(t, []string{"q"}, updated.Tags)
		assert.Equal(t, "zed", *updated.AssignedTo)
		assert.Equal(t, due, *updated.DueDate)
	})

	t.Run("empty tags slice replaces", func(t *testing.T) {
		s := newEmptyService()
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "T", Tags: []string{"a"}})
		updated, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Tags: []string{}})
		require.NoError(t, err)
		assert.Empty(t, updated.Tags)
	})

	t.Run("not found", func(t *testing.T) {
		s := newEmptyService()
		got, err := s.UpdateTask("nope", models.UpdateTaskRequest{Title: sp("x")})
		assert.Nil(t, got)
		assert.EqualError(t, err, "task with ID nope not found")
	})

	t.Run("invalid status", func(t *testing.T) {
		s := newEmptyService()
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "T"})
		bad := models.TaskStatus("bogus")
		got, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &bad})
		assert.Nil(t, got)
		assert.EqualError(t, err, "invalid status: bogus")
		assert.Equal(t, models.TaskStatusPending, task.Status)
	})

	t.Run("invalid priority", func(t *testing.T) {
		s := newEmptyService()
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "T"})
		bad := models.TaskPriority("bogus")
		got, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Priority: &bad})
		assert.Nil(t, got)
		assert.EqualError(t, err, "invalid priority: bogus")
		assert.Equal(t, models.TaskPriorityMedium, task.Priority)
	})

	t.Run("completed sets CompletedAt once", func(t *testing.T) {
		s := newEmptyService()
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "T"})
		done := models.TaskStatusCompleted
		updated, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &done})
		require.NoError(t, err)
		require.NotNil(t, updated.CompletedAt)
		first := *updated.CompletedAt

		time.Sleep(time.Millisecond)
		updated, err = s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &done})
		require.NoError(t, err)
		assert.Equal(t, first, *updated.CompletedAt)
	})
}

func TestUpdateTaskStatusTransitions(t *testing.T) {
	statuses := []models.TaskStatus{
		models.TaskStatusPending, models.TaskStatusInProgress, models.TaskStatusCompleted,
		models.TaskStatusCancelled, models.TaskStatusOnHold,
	}
	for _, from := range statuses {
		for _, to := range statuses {
			t.Run(fmt.Sprintf("%s_to_%s", from, to), func(t *testing.T) {
				s := newEmptyService()
				task := mustCreate(t, s, models.CreateTaskRequest{Title: "T"})
				_, err := s.UpdateTaskStatus(task.ID, from)
				require.NoError(t, err)
				got, err := s.UpdateTaskStatus(task.ID, to)
				require.NoError(t, err)
				assert.Equal(t, to, got.Status)
				if from == models.TaskStatusCompleted || to == models.TaskStatusCompleted {
					assert.NotNil(t, got.CompletedAt)
				} else {
					assert.Nil(t, got.CompletedAt)
				}
			})
		}
	}

	t.Run("invalid", func(t *testing.T) {
		s := newEmptyService()
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "T"})
		_, err := s.UpdateTaskStatus(task.ID, "bogus")
		assert.Error(t, err)
	})
	t.Run("not found", func(t *testing.T) {
		s := newEmptyService()
		_, err := s.UpdateTaskStatus("x", models.TaskStatusCompleted)
		assert.EqualError(t, err, "task with ID x not found")
	})
}

func TestDeleteTask(t *testing.T) {
	s := newEmptyService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "T"})
	require.NoError(t, s.DeleteTask(task.ID))
	_, err := s.GetTask(task.ID)
	assert.Error(t, err)
	assert.EqualError(t, s.DeleteTask(task.ID), fmt.Sprintf("task with ID %s not found", task.ID))
}

func TestListTasksFilters(t *testing.T) {
	s := newEmptyService()
	a := mustCreate(t, s, models.CreateTaskRequest{Title: "A", Tags: []string{"go", "api"}, AssignedTo: sp("amy")})
	mustCreate(t, s, models.CreateTaskRequest{Title: "B", Tags: []string{"go"}, AssignedTo: sp("bob")})
	mustCreate(t, s, models.CreateTaskRequest{Title: "C", Tags: []string{"rust"}})
	done := models.TaskStatusCompleted
	_, err := s.UpdateTask(a.ID, models.UpdateTaskRequest{Status: &done})
	require.NoError(t, err)

	tests := []struct {
		name  string
		query models.ListTasksQuery
		want  []string
	}{
		{"no filter", models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderCreatedAtAsc}, []string{"A", "B", "C"}},
		{"status completed", models.ListTasksQuery{PageSize: 10, Status: models.TaskStatusCompleted}, []string{"A"}},
		{"status pending", models.ListTasksQuery{PageSize: 10, Status: models.TaskStatusPending, SortOrder: models.SortOrderCreatedAtAsc}, []string{"B", "C"}},
		{"status none match", models.ListTasksQuery{PageSize: 10, Status: models.TaskStatusOnHold}, nil},
		{"assigned_to", models.ListTasksQuery{PageSize: 10, AssignedTo: "bob"}, []string{"B"}},
		{"assigned_to none", models.ListTasksQuery{PageSize: 10, AssignedTo: "nobody"}, nil},
		{"single tag", models.ListTasksQuery{PageSize: 10, Tags: "go", SortOrder: models.SortOrderCreatedAtAsc}, []string{"A", "B"}},
		{"multiple tags AND", models.ListTasksQuery{PageSize: 10, Tags: "go, api"}, []string{"A"}},
		{"tag missing", models.ListTasksQuery{PageSize: 10, Tags: "go,python"}, nil},
		{"combined", models.ListTasksQuery{PageSize: 10, Tags: "go", Status: models.TaskStatusPending, AssignedTo: "bob"}, []string{"B"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := s.ListTasks(tt.query)
			require.NoError(t, err)
			assert.Equal(t, len(tt.want), res.TotalCount)
			if tt.want == nil {
				assert.Empty(t, res.Tasks)
			} else {
				assert.Equal(t, tt.want, titles(res.Tasks))
			}
		})
	}
}

func TestListTasksSorting(t *testing.T) {
	s := newEmptyService()
	d1 := time.Now().Add(1 * time.Hour)
	d2 := time.Now().Add(2 * time.Hour)
	d3 := time.Now().Add(3 * time.Hour)
	mustCreate(t, s, models.CreateTaskRequest{Title: "one", Priority: models.TaskPriorityLow, DueDate: &d2})
	time.Sleep(2 * time.Millisecond)
	mustCreate(t, s, models.CreateTaskRequest{Title: "two", Priority: models.TaskPriorityCritical, DueDate: &d1})
	time.Sleep(2 * time.Millisecond)
	mustCreate(t, s, models.CreateTaskRequest{Title: "three", Priority: models.TaskPriorityMedium, DueDate: &d3})
	time.Sleep(2 * time.Millisecond)
	mustCreate(t, s, models.CreateTaskRequest{Title: "four", Priority: models.TaskPriorityHigh})

	tests := []struct {
		order models.SortOrder
		want  []string
	}{
		{models.SortOrderCreatedAtAsc, []string{"one", "two", "three", "four"}},
		{models.SortOrderCreatedAtDesc, []string{"four", "three", "two", "one"}},
		{models.SortOrderPriorityAsc, []string{"one", "three", "four", "two"}},
		{models.SortOrderPriorityDesc, []string{"two", "four", "three", "one"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.order), func(t *testing.T) {
			res, err := s.ListTasks(models.ListTasksQuery{PageSize: 10, SortOrder: tt.order})
			require.NoError(t, err)
			assert.Equal(t, tt.want, titles(res.Tasks))
		})
	}

	t.Run("due_date_asc", func(t *testing.T) {
		res, _ := s.ListTasks(models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderDueDateAsc})
		got := titles(res.Tasks)
		assert.Equal(t, []string{"two", "one", "three"}, got[:3])
	})
	t.Run("due_date_desc", func(t *testing.T) {
		res, _ := s.ListTasks(models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderDueDateDesc})
		got := titles(res.Tasks)
		assert.Equal(t, []string{"three", "one", "two"}, got[:3])
	})
	t.Run("no sort order does not fail", func(t *testing.T) {
		res, err := s.ListTasks(models.ListTasksQuery{PageSize: 10})
		require.NoError(t, err)
		assert.Len(t, res.Tasks, 4)
	})
}

func TestListTasksPagination(t *testing.T) {
	s := newEmptyService()
	for i := 0; i < 5; i++ {
		mustCreate(t, s, models.CreateTaskRequest{Title: strconv.Itoa(i)})
		time.Sleep(time.Millisecond)
	}
	q := models.ListTasksQuery{PageSize: 2, SortOrder: models.SortOrderCreatedAtAsc}

	res, err := s.ListTasks(q)
	require.NoError(t, err)
	assert.Equal(t, []string{"0", "1"}, titles(res.Tasks))
	assert.Equal(t, "2", res.NextPageToken)
	assert.Equal(t, 5, res.TotalCount)

	q.PageToken = res.NextPageToken
	res, _ = s.ListTasks(q)
	assert.Equal(t, []string{"2", "3"}, titles(res.Tasks))
	assert.Equal(t, "4", res.NextPageToken)

	q.PageToken = res.NextPageToken
	res, _ = s.ListTasks(q)
	assert.Equal(t, []string{"4"}, titles(res.Tasks))
	assert.Empty(t, res.NextPageToken)

	t.Run("token beyond end", func(t *testing.T) {
		q.PageToken = "100"
		res, err := s.ListTasks(q)
		require.NoError(t, err)
		assert.Empty(t, res.Tasks)
		assert.Empty(t, res.NextPageToken)
		assert.Equal(t, 5, res.TotalCount)
	})
	t.Run("non-numeric token starts at beginning", func(t *testing.T) {
		q.PageToken = "abc"
		res, _ := s.ListTasks(q)
		assert.Equal(t, []string{"0", "1"}, titles(res.Tasks))
	})
	t.Run("negative token does not panic", func(t *testing.T) {
		q.PageToken = "-1"
		res, err := s.ListTasks(q)
		require.NoError(t, err)
		assert.Equal(t, []string{"0", "1"}, titles(res.Tasks))
	})
	t.Run("page size zero uses default", func(t *testing.T) {
		res, _ := s.ListTasks(models.ListTasksQuery{PageSize: 0})
		assert.Len(t, res.Tasks, 5)
	})
	t.Run("page size clamped to 100", func(t *testing.T) {
		res, _ := s.ListTasks(models.ListTasksQuery{PageSize: 1000})
		assert.Len(t, res.Tasks, 5)
	})
	t.Run("exact fit has no next token", func(t *testing.T) {
		res, _ := s.ListTasks(models.ListTasksQuery{PageSize: 5})
		assert.Empty(t, res.NextPageToken)
	})
}

func TestSearchTasks(t *testing.T) {
	s := newEmptyService()
	mustCreate(t, s, models.CreateTaskRequest{Title: "Deploy Server", Description: "plain", Tags: []string{"ops"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Other", Description: "deploy notes here", Tags: []string{"ops"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Third", Description: "nothing", Tags: []string{"x", "DEPLOYMENT"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Best", Description: "deploy", Tags: []string{"deploy", "deploy2"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Unrelated", Description: "zzz"})

	t.Run("scoring order", func(t *testing.T) {
		res := s.SearchTasks(models.SearchTasksQuery{Query: "deploy", PageSize: 20})
		assert.Equal(t, 4, res.TotalCount)
		assert.Equal(t, "deploy", res.Query)
		// Best: description(2)+tag(1)=3; Deploy Server: title(3); Other: 2; Third: 1
		assert.Equal(t, "Third", res.Tasks[3].Title)
		assert.Equal(t, "Other", res.Tasks[2].Title)
		assert.ElementsMatch(t, []string{"Best", "Deploy Server"}, titles(res.Tasks[:2]))
	})
	t.Run("case insensitive", func(t *testing.T) {
		res := s.SearchTasks(models.SearchTasksQuery{Query: "DePlOy sErVeR", PageSize: 20})
		require.Len(t, res.Tasks, 1)
		assert.Equal(t, "Deploy Server", res.Tasks[0].Title)
		assert.Equal(t, "DePlOy sErVeR", res.Query)
	})
	t.Run("limit", func(t *testing.T) {
		res := s.SearchTasks(models.SearchTasksQuery{Query: "deploy", PageSize: 2})
		assert.Len(t, res.Tasks, 2)
		assert.Equal(t, 4, res.TotalCount)
	})
	t.Run("zero limit uses default", func(t *testing.T) {
		res := s.SearchTasks(models.SearchTasksQuery{Query: "deploy"})
		assert.Len(t, res.Tasks, 4)
	})
	t.Run("tag match", func(t *testing.T) {
		res := s.SearchTasks(models.SearchTasksQuery{Query: "ops", PageSize: 20})
		assert.Equal(t, 2, res.TotalCount)
	})
	t.Run("no match yields empty non-nil list", func(t *testing.T) {
		res := s.SearchTasks(models.SearchTasksQuery{Query: "qqqq", PageSize: 20})
		assert.Equal(t, 0, res.TotalCount)
		assert.NotNil(t, res.Tasks)
		assert.Empty(t, res.Tasks)
	})
}

func TestGetStats(t *testing.T) {
	s := newEmptyService()
	empty := s.GetStats()
	assert.Equal(t, 0, empty.Total)
	assert.Len(t, empty.ByStatus, 5)
	assert.Len(t, empty.ByPriority, 4)

	a := mustCreate(t, s, models.CreateTaskRequest{Title: "a", Priority: models.TaskPriorityHigh})
	mustCreate(t, s, models.CreateTaskRequest{Title: "b"})
	mustCreate(t, s, models.CreateTaskRequest{Title: "c", Priority: models.TaskPriorityHigh})
	_, err := s.UpdateTaskStatus(a.ID, models.TaskStatusCompleted)
	require.NoError(t, err)

	st := s.GetStats()
	assert.Equal(t, 3, st.Total)
	assert.Equal(t, 1, st.ByStatus[models.TaskStatusCompleted])
	assert.Equal(t, 2, st.ByStatus[models.TaskStatusPending])
	assert.Equal(t, 0, st.ByStatus[models.TaskStatusOnHold])
	assert.Equal(t, 2, st.ByPriority[models.TaskPriorityHigh])
	assert.Equal(t, 1, st.ByPriority[models.TaskPriorityMedium])
	assert.Equal(t, 0, st.ByPriority[models.TaskPriorityLow])
}

func TestTaskServiceConcurrency(t *testing.T) {
	s := newEmptyService()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			task, err := s.CreateTask(models.CreateTaskRequest{Title: strconv.Itoa(i)})
			assert.NoError(t, err)
			_, _ = s.ListTasks(models.ListTasksQuery{PageSize: 5})
			_ = s.GetStats()
			_ = s.SearchTasks(models.SearchTasksQuery{Query: "1", PageSize: 5})
			_, _ = s.UpdateTaskStatus(task.ID, models.TaskStatusInProgress)
		}(i)
	}
	wg.Wait()
	assert.Equal(t, 20, s.GetStats().Total)
}
