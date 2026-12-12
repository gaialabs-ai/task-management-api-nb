package services

import (
	"fmt"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newEmptyService returns a service with sample data removed.
func newEmptyService() *TaskService {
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

func strp(s string) *string { return &s }

func TestNewTaskServiceSampleData(t *testing.T) {
	s := NewTaskService()
	resp, err := s.ListTasks(models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	assert.Equal(t, 2, resp.TotalCount)
}

func TestCreateTask(t *testing.T) {
	s := newEmptyService()

	t.Run("defaults", func(t *testing.T) {
		task := mustCreate(t, s, models.CreateTaskRequest{Title: "A"})
		_, err := uuid.Parse(task.ID)
		assert.NoError(t, err)
		assert.Equal(t, models.TaskStatusPending, task.Status)
		assert.Equal(t, models.TaskPriorityMedium, task.Priority)
		assert.NotNil(t, task.Tags)
		assert.Empty(t, task.Tags)
		assert.Equal(t, "system", task.CreatedBy)
		assert.Nil(t, task.CompletedAt)
		assert.False(t, task.CreatedAt.IsZero())
		assert.Equal(t, task.CreatedAt, task.UpdatedAt)
	})

	t.Run("all fields", func(t *testing.T) {
		due := time.Now().Add(time.Hour)
		task := mustCreate(t, s, models.CreateTaskRequest{
			Title: "B", Description: "desc", Priority: models.TaskPriorityCritical,
			Tags: []string{"x", "y"}, AssignedTo: strp("bob"), DueDate: &due,
		})
		assert.Equal(t, "desc", task.Description)
		assert.Equal(t, models.TaskPriorityCritical, task.Priority)
		assert.Equal(t, []string{"x", "y"}, task.Tags)
		assert.Equal(t, "bob", *task.AssignedTo)
		assert.Equal(t, due, *task.DueDate)
		got, err := s.GetTask(task.ID)
		require.NoError(t, err)
		assert.Equal(t, task, got)
	})

	t.Run("invalid priority", func(t *testing.T) {
		before := len(s.tasks)
		task, err := s.CreateTask(models.CreateTaskRequest{Title: "C", Priority: "bogus"})
		assert.Error(t, err)
		assert.Nil(t, task)
		assert.Len(t, s.tasks, before)
	})
}

func TestGetTaskNotFound(t *testing.T) {
	s := newEmptyService()
	task, err := s.GetTask("nope")
	assert.Nil(t, task)
	assert.EqualError(t, err, "task with ID nope not found")
}

func TestUpdateTask(t *testing.T) {
	s := newEmptyService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "orig", Description: "d", Tags: []string{"a"}})
	origUpdated := task.UpdatedAt
	time.Sleep(2 * time.Millisecond)

	due := time.Now().Add(24 * time.Hour)
	status := models.TaskStatusInProgress
	prio := models.TaskPriorityLow
	updated, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{
		Title: strp("new"), Description: strp("nd"), Status: &status, Priority: &prio,
		Tags: []string{"b", "c"}, AssignedTo: strp("alice"), DueDate: &due,
	})
	require.NoError(t, err)
	assert.Equal(t, "new", updated.Title)
	assert.Equal(t, "nd", updated.Description)
	assert.Equal(t, models.TaskStatusInProgress, updated.Status)
	assert.Equal(t, models.TaskPriorityLow, updated.Priority)
	assert.Equal(t, []string{"b", "c"}, updated.Tags)
	assert.Equal(t, "alice", *updated.AssignedTo)
	assert.Equal(t, due, *updated.DueDate)
	assert.True(t, updated.UpdatedAt.After(origUpdated))
	assert.Nil(t, updated.CompletedAt)

	t.Run("partial update leaves other fields", func(t *testing.T) {
		u, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Title: strp("only title")})
		require.NoError(t, err)
		assert.Equal(t, "only title", u.Title)
		assert.Equal(t, "nd", u.Description)
		assert.Equal(t, []string{"b", "c"}, u.Tags)
		assert.Equal(t, models.TaskStatusInProgress, u.Status)
	})

	t.Run("not found", func(t *testing.T) {
		u, err := s.UpdateTask(uuid.NewString(), models.UpdateTaskRequest{})
		assert.Nil(t, u)
		assert.ErrorContains(t, err, "not found")
	})

	t.Run("invalid status", func(t *testing.T) {
		bad := models.TaskStatus("bogus")
		u, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &bad})
		assert.Nil(t, u)
		assert.ErrorContains(t, err, "invalid status")
	})

	t.Run("invalid priority", func(t *testing.T) {
		bad := models.TaskPriority("bogus")
		u, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{Priority: &bad})
		assert.Nil(t, u)
		assert.ErrorContains(t, err, "invalid priority")
	})
}

func TestStatusTransitions(t *testing.T) {
	s := newEmptyService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "t"})

	all := []models.TaskStatus{
		models.TaskStatusInProgress, models.TaskStatusOnHold, models.TaskStatusCancelled,
		models.TaskStatusPending, models.TaskStatusCompleted,
	}
	for _, st := range all[:4] {
		u, err := s.UpdateTaskStatus(task.ID, st)
		require.NoError(t, err)
		assert.Equal(t, st, u.Status)
		assert.Nil(t, u.CompletedAt, "status %s must not set CompletedAt", st)
	}

	u, err := s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	require.NotNil(t, u.CompletedAt)
	first := *u.CompletedAt

	// Completing again keeps the original timestamp.
	time.Sleep(2 * time.Millisecond)
	u, err = s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	assert.Equal(t, first, *u.CompletedAt)

	// Leaving completed retains CompletedAt (current behaviour).
	u, err = s.UpdateTaskStatus(task.ID, models.TaskStatusPending)
	require.NoError(t, err)
	assert.NotNil(t, u.CompletedAt)

	_, err = s.UpdateTaskStatus(task.ID, "bogus")
	assert.Error(t, err)
	_, err = s.UpdateTaskStatus(uuid.NewString(), models.TaskStatusCompleted)
	assert.ErrorContains(t, err, "not found")
}

func TestDeleteTask(t *testing.T) {
	s := newEmptyService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "t"})
	require.NoError(t, s.DeleteTask(task.ID))
	_, err := s.GetTask(task.ID)
	assert.Error(t, err)
	assert.ErrorContains(t, s.DeleteTask(task.ID), "not found")
}

func seedList(t *testing.T) (*TaskService, []*models.Task) {
	s := newEmptyService()
	d1 := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2030, 6, 1, 0, 0, 0, 0, time.UTC)
	var out []*models.Task
	out = append(out, mustCreate(t, s, models.CreateTaskRequest{Title: "t0", Priority: models.TaskPriorityLow, Tags: []string{"a", "b"}, AssignedTo: strp("bob"), DueDate: &d2}))
	time.Sleep(2 * time.Millisecond)
	out = append(out, mustCreate(t, s, models.CreateTaskRequest{Title: "t1", Priority: models.TaskPriorityCritical, Tags: []string{"a"}, AssignedTo: strp("alice"), DueDate: &d1}))
	time.Sleep(2 * time.Millisecond)
	out = append(out, mustCreate(t, s, models.CreateTaskRequest{Title: "t2", Priority: models.TaskPriorityMedium, Tags: []string{"b", "c"}}))
	time.Sleep(2 * time.Millisecond)
	out = append(out, mustCreate(t, s, models.CreateTaskRequest{Title: "t3", Priority: models.TaskPriorityHigh}))
	_, err := s.UpdateTaskStatus(out[1].ID, models.TaskStatusCompleted)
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

func TestListTasksFilters(t *testing.T) {
	s, _ := seedList(t)
	tests := []struct {
		name  string
		query models.ListTasksQuery
		want  []string
	}{
		{"no filter", models.ListTasksQuery{PageSize: 20, SortOrder: models.SortOrderCreatedAtAsc}, []string{"t0", "t1", "t2", "t3"}},
		{"status", models.ListTasksQuery{PageSize: 20, Status: models.TaskStatusCompleted}, []string{"t1"}},
		{"status none", models.ListTasksQuery{PageSize: 20, Status: models.TaskStatusOnHold}, nil},
		{"assigned_to", models.ListTasksQuery{PageSize: 20, AssignedTo: "bob"}, []string{"t0"}},
		{"assigned_to none", models.ListTasksQuery{PageSize: 20, AssignedTo: "zed"}, nil},
		{"single tag", models.ListTasksQuery{PageSize: 20, Tags: "a", SortOrder: models.SortOrderCreatedAtAsc}, []string{"t0", "t1"}},
		{"all tags", models.ListTasksQuery{PageSize: 20, Tags: "a, b"}, []string{"t0"}},
		{"unknown tag", models.ListTasksQuery{PageSize: 20, Tags: "zzz"}, nil},
		{"combined", models.ListTasksQuery{PageSize: 20, Tags: "a", Status: models.TaskStatusCompleted, AssignedTo: "alice"}, []string{"t1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := s.ListTasks(tt.query)
			require.NoError(t, err)
			assert.Equal(t, tt.want, titles(resp.Tasks))
			assert.Equal(t, len(tt.want), resp.TotalCount)
		})
	}
}

func TestListTasksSorting(t *testing.T) {
	s, _ := seedList(t)
	tests := []struct {
		order models.SortOrder
		want  []string
		n     int // compare only first n
	}{
		{models.SortOrderCreatedAtAsc, []string{"t0", "t1", "t2", "t3"}, 4},
		{models.SortOrderCreatedAtDesc, []string{"t3", "t2", "t1", "t0"}, 4},
		{models.SortOrderPriorityAsc, []string{"t0", "t2", "t3", "t1"}, 4},
		{models.SortOrderPriorityDesc, []string{"t1", "t3", "t2", "t0"}, 4},
		{models.SortOrderDueDateAsc, []string{"t1", "t0"}, 2},
		{models.SortOrderDueDateDesc, []string{"t0", "t1"}, 2},
	}
	for _, tt := range tests {
		t.Run(string(tt.order), func(t *testing.T) {
			resp, err := s.ListTasks(models.ListTasksQuery{PageSize: 20, SortOrder: tt.order})
			require.NoError(t, err)
			require.Len(t, resp.Tasks, 4)
			assert.Equal(t, tt.want, titles(resp.Tasks)[:tt.n])
		})
	}
}

func TestListTasksPagination(t *testing.T) {
	s := newEmptyService()
	for i := 0; i < 5; i++ {
		mustCreate(t, s, models.CreateTaskRequest{Title: fmt.Sprintf("t%d", i)})
		time.Sleep(time.Millisecond)
	}
	q := models.ListTasksQuery{PageSize: 2, SortOrder: models.SortOrderCreatedAtAsc}

	p1, err := s.ListTasks(q)
	require.NoError(t, err)
	assert.Equal(t, []string{"t0", "t1"}, titles(p1.Tasks))
	assert.Equal(t, "2", p1.NextPageToken)
	assert.Equal(t, 5, p1.TotalCount)

	q.PageToken = p1.NextPageToken
	p2, _ := s.ListTasks(q)
	assert.Equal(t, []string{"t2", "t3"}, titles(p2.Tasks))
	assert.Equal(t, "4", p2.NextPageToken)

	q.PageToken = p2.NextPageToken
	p3, _ := s.ListTasks(q)
	assert.Equal(t, []string{"t4"}, titles(p3.Tasks))
	assert.Empty(t, p3.NextPageToken)

	t.Run("token past end", func(t *testing.T) {
		q.PageToken = "99"
		r, err := s.ListTasks(q)
		require.NoError(t, err)
		assert.Empty(t, r.Tasks)
		assert.Empty(t, r.NextPageToken)
		assert.Equal(t, 5, r.TotalCount)
	})

	t.Run("garbage token starts at beginning", func(t *testing.T) {
		q.PageToken = "abc"
		r, _ := s.ListTasks(q)
		assert.Equal(t, []string{"t0", "t1"}, titles(r.Tasks))
	})

	t.Run("page size clamping", func(t *testing.T) {
		r, _ := s.ListTasks(models.ListTasksQuery{PageSize: 0})
		assert.Len(t, r.Tasks, 5)
		r, _ = s.ListTasks(models.ListTasksQuery{PageSize: 1000})
		assert.Len(t, r.Tasks, 5)
	})

	t.Run("empty store", func(t *testing.T) {
		r, err := newEmptyService().ListTasks(models.ListTasksQuery{PageSize: 20})
		require.NoError(t, err)
		assert.Empty(t, r.Tasks)
		assert.Equal(t, 0, r.TotalCount)
	})
}

func TestSearchTasks(t *testing.T) {
	s := newEmptyService()
	mustCreate(t, s, models.CreateTaskRequest{Title: "other", Description: "mentions Widget here"})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Widget builder", Tags: []string{"misc"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "third", Tags: []string{"WIDGETS"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "unrelated"})

	r := s.SearchTasks(models.SearchTasksQuery{Query: "widget", PageSize: 20})
	assert.Equal(t, 3, r.TotalCount)
	assert.Equal(t, "widget", r.Query)
	assert.Equal(t, []string{"Widget builder", "other", "third"}, titles(r.Tasks))

	r = s.SearchTasks(models.SearchTasksQuery{Query: "WIDGET", PageSize: 2})
	assert.Equal(t, 3, r.TotalCount)
	assert.Len(t, r.Tasks, 2)

	r = s.SearchTasks(models.SearchTasksQuery{Query: "nomatch", PageSize: 20})
	assert.Equal(t, 0, r.TotalCount)
	assert.NotNil(t, r.Tasks)
	assert.Empty(t, r.Tasks)

	r = s.SearchTasks(models.SearchTasksQuery{Query: "widget", PageSize: 0})
	assert.Len(t, r.Tasks, 3)
}

func TestGetStats(t *testing.T) {
	s := newEmptyService()
	st := s.GetStats()
	assert.Equal(t, 0, st.Total)
	assert.Len(t, st.ByStatus, 5)
	assert.Len(t, st.ByPriority, 4)

	a := mustCreate(t, s, models.CreateTaskRequest{Title: "a", Priority: models.TaskPriorityHigh})
	mustCreate(t, s, models.CreateTaskRequest{Title: "b"})
	_, err := s.UpdateTaskStatus(a.ID, models.TaskStatusCompleted)
	require.NoError(t, err)

	st = s.GetStats()
	assert.Equal(t, 2, st.Total)
	assert.Equal(t, 1, st.ByStatus[models.TaskStatusCompleted])
	assert.Equal(t, 1, st.ByStatus[models.TaskStatusPending])
	assert.Equal(t, 0, st.ByStatus[models.TaskStatusOnHold])
	assert.Equal(t, 1, st.ByPriority[models.TaskPriorityHigh])
	assert.Equal(t, 1, st.ByPriority[models.TaskPriorityMedium])
	assert.Equal(t, 0, st.ByPriority[models.TaskPriorityLow])
}

func TestCommentService(t *testing.T) {
	ts := newEmptyService()
	cs := NewCommentService(ts)
	task := mustCreate(t, ts, models.CreateTaskRequest{Title: "t"})

	empty, err := cs.ListComments(task.ID)
	require.NoError(t, err)
	assert.NotNil(t, empty.Comments)
	assert.Empty(t, empty.Comments)
	assert.Equal(t, 0, empty.Total)

	c1, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "bob", Body: "one"})
	require.NoError(t, err)
	_, err = uuid.Parse(c1.ID)
	assert.NoError(t, err)
	assert.Equal(t, task.ID, c1.TaskID)
	assert.Equal(t, "bob", c1.Author)
	assert.Equal(t, "one", c1.Body)
	time.Sleep(2 * time.Millisecond)
	c2, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "al", Body: "two"})
	require.NoError(t, err)

	list, err := cs.ListComments(task.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, list.Total)
	assert.Equal(t, c1.ID, list.Comments[0].ID)
	assert.Equal(t, c2.ID, list.Comments[1].ID)

	require.NoError(t, cs.DeleteComment(task.ID, c1.ID))
	list, _ = cs.ListComments(task.ID)
	assert.Equal(t, 1, list.Total)
	assert.Equal(t, c2.ID, list.Comments[0].ID)

	assert.ErrorContains(t, cs.DeleteComment(task.ID, c1.ID), "comment with ID")

	missing := uuid.NewString()
	_, err = cs.ListComments(missing)
	assert.ErrorContains(t, err, "not found")
	_, err = cs.AddComment(missing, models.CreateCommentRequest{Author: "a", Body: "b"})
	assert.ErrorContains(t, err, "not found")
	assert.ErrorContains(t, cs.DeleteComment(missing, c2.ID), "not found")
}
