package services

import (
	"errors"
	"fmt"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apperr"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewTaskServiceSampleData(t *testing.T) {
	s := NewTaskService()
	resp, err := s.ListTasks(models.ListTasksQuery{PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, 2, resp.TotalCount)
}

func TestCreateTask(t *testing.T) {
	s := NewTaskService()
	task, err := s.CreateTask(models.CreateTaskRequest{Title: "x"})
	require.NoError(t, err)
	assert.Equal(t, models.TaskPriorityMedium, task.Priority)
	assert.Equal(t, models.TaskStatusPending, task.Status)
	assert.NotNil(t, task.Tags)

	_, err = s.CreateTask(models.CreateTaskRequest{Title: "x", Priority: "bogus"})
	assert.Error(t, err)
}

func TestGetTaskNotFound(t *testing.T) {
	s := NewTaskService()
	_, err := s.GetTask("nope")
	assert.Error(t, err)
}

func TestUpdateTask(t *testing.T) {
	s := NewTaskService()
	task, _ := s.CreateTask(models.CreateTaskRequest{Title: "x"})
	title, desc, assignee := "new", "d", "alice"
	status := models.TaskStatusCompleted
	prio := models.TaskPriorityCritical
	due := time.Now().Add(time.Hour)
	updated, err := s.UpdateTask(task.ID, models.UpdateTaskRequest{
		Title: &title, Description: &desc, Status: &status, Priority: &prio,
		Tags: []string{"a"}, AssignedTo: &assignee, DueDate: &due,
	})
	require.NoError(t, err)
	assert.Equal(t, "new", updated.Title)
	assert.Equal(t, "d", updated.Description)
	assert.Equal(t, models.TaskStatusCompleted, updated.Status)
	assert.NotNil(t, updated.CompletedAt)
	assert.Equal(t, models.TaskPriorityCritical, updated.Priority)
	assert.Equal(t, []string{"a"}, updated.Tags)
	assert.Equal(t, "alice", *updated.AssignedTo)
	assert.NotNil(t, updated.DueDate)

	_, err = s.UpdateTask("nope", models.UpdateTaskRequest{})
	assert.Error(t, err)
	bad := models.TaskStatus("bogus")
	_, err = s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &bad})
	assert.Error(t, err)
	badP := models.TaskPriority("bogus")
	_, err = s.UpdateTask(task.ID, models.UpdateTaskRequest{Priority: &badP})
	assert.Error(t, err)
}

func TestUpdateTaskStatusAndDelete(t *testing.T) {
	s := NewTaskService()
	task, _ := s.CreateTask(models.CreateTaskRequest{Title: "x"})
	got, err := s.UpdateTaskStatus(task.ID, models.TaskStatusOnHold)
	require.NoError(t, err)
	assert.Equal(t, models.TaskStatusOnHold, got.Status)
	require.NoError(t, s.DeleteTask(task.ID))
	assert.Error(t, s.DeleteTask(task.ID))
}

func TestListTasksFilterSortPaginate(t *testing.T) {
	s := &TaskService{tasks: map[string]*models.Task{}}
	alice := "alice"
	d1 := time.Now().Add(time.Hour)
	d2 := time.Now().Add(2 * time.Hour)
	for _, r := range []models.CreateTaskRequest{
		{Title: "a", Priority: models.TaskPriorityLow, Tags: []string{"x"}, AssignedTo: &alice, DueDate: &d2},
		{Title: "b", Priority: models.TaskPriorityCritical, Tags: []string{"x", "y"}, DueDate: &d1},
		{Title: "c", Priority: models.TaskPriorityHigh},
	} {
		_, err := s.CreateTask(r)
		require.NoError(t, err)
		time.Sleep(2 * time.Millisecond)
	}
	titles := func(q models.ListTasksQuery) []string {
		resp, err := s.ListTasks(q)
		require.NoError(t, err)
		var out []string
		for _, tk := range resp.Tasks {
			out = append(out, tk.Title)
		}
		return out
	}
	assert.Equal(t, []string{"a", "b", "c"}, titles(models.ListTasksQuery{SortOrder: models.SortOrderCreatedAtAsc}))
	assert.Equal(t, []string{"c", "b", "a"}, titles(models.ListTasksQuery{SortOrder: models.SortOrderCreatedAtDesc}))
	assert.Equal(t, []string{"a", "c", "b"}, titles(models.ListTasksQuery{SortOrder: models.SortOrderPriorityAsc}))
	assert.Equal(t, []string{"b", "c", "a"}, titles(models.ListTasksQuery{SortOrder: models.SortOrderPriorityDesc}))
	assert.Equal(t, []string{"b", "a", "c"}, titles(models.ListTasksQuery{SortOrder: models.SortOrderDueDateAsc}))
	assert.Equal(t, []string{"a", "b", "c"}, titles(models.ListTasksQuery{SortOrder: models.SortOrderDueDateDesc}))
	assert.Equal(t, []string{"a"}, titles(models.ListTasksQuery{AssignedTo: "alice"}))
	assert.Equal(t, []string{"b"}, titles(models.ListTasksQuery{Tags: "x, y"}))

	resp, _ := s.ListTasks(models.ListTasksQuery{PageSize: 2, SortOrder: models.SortOrderCreatedAtAsc})
	assert.Equal(t, "2", resp.NextPageToken)
	assert.Equal(t, 3, resp.TotalCount)
	resp, _ = s.ListTasks(models.ListTasksQuery{PageSize: 2, PageToken: "2", SortOrder: models.SortOrderCreatedAtAsc})
	assert.Len(t, resp.Tasks, 1)
	assert.Empty(t, resp.NextPageToken)
	resp, _ = s.ListTasks(models.ListTasksQuery{PageSize: 2, PageToken: "9223372036854775807"})
	assert.Empty(t, resp.Tasks)
	assert.Empty(t, resp.NextPageToken)
	resp, _ = s.ListTasks(models.ListTasksQuery{PageSize: 500})
	assert.Len(t, resp.Tasks, 3)
	resp, _ = s.ListTasks(models.ListTasksQuery{})
	assert.Len(t, resp.Tasks, 3)
}

func TestGetStats(t *testing.T) {
	s := NewTaskService()
	stats := s.GetStats()
	assert.Equal(t, 2, stats.Total)
	assert.Len(t, stats.ByStatus, 5)
	assert.Len(t, stats.ByPriority, 4)
}

func TestSearchTasksRanking(t *testing.T) {
	s := &TaskService{tasks: map[string]*models.Task{}}
	s.CreateTask(models.CreateTaskRequest{Title: "other", Description: "has foo here"})
	s.CreateTask(models.CreateTaskRequest{Title: "Foo title"})
	s.CreateTask(models.CreateTaskRequest{Title: "z", Tags: []string{"FOO"}})
	resp := s.SearchTasks(models.SearchTasksQuery{Query: "foo", PageSize: 20})
	require.Equal(t, 3, resp.TotalCount)
	assert.Equal(t, "Foo title", resp.Tasks[0].Title)
	assert.Equal(t, "other", resp.Tasks[1].Title)
	assert.Equal(t, "z", resp.Tasks[2].Title)
	assert.Equal(t, "foo", resp.Query)
	resp = s.SearchTasks(models.SearchTasksQuery{Query: "foo", PageSize: 1})
	assert.Len(t, resp.Tasks, 1)
	assert.Equal(t, 3, resp.TotalCount)
	resp = s.SearchTasks(models.SearchTasksQuery{Query: "foo"})
	assert.Len(t, resp.Tasks, 3)
}

func TestConcurrentAccess(t *testing.T) {
	s := NewTaskService()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			task, err := s.CreateTask(models.CreateTaskRequest{Title: fmt.Sprintf("t%d", i)})
			if err != nil {
				return
			}
			st := models.TaskStatusInProgress
			s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &st})
			s.GetTask(task.ID)
			s.ListTasks(models.ListTasksQuery{PageSize: 100})
			s.SearchTasks(models.SearchTasksQuery{Query: "t"})
			s.GetStats()
		}(i)
	}
	wg.Wait()
}

func TestErrorKinds(t *testing.T) {
	s := NewTaskService()
	_, err := s.GetTask("nope")
	assert.True(t, errors.Is(err, apperr.ErrNotFound))
	assert.Equal(t, "task with ID nope not found", err.Error())
	_, err = s.CreateTask(models.CreateTaskRequest{Title: "x", Priority: "bogus"})
	assert.True(t, errors.Is(err, apperr.ErrValidation))
	bad := models.TaskStatus("bogus")
	task, _ := s.CreateTask(models.CreateTaskRequest{Title: "x"})
	_, err = s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &bad})
	assert.True(t, errors.Is(err, apperr.ErrValidation))
	assert.True(t, errors.Is(s.DeleteTask("nope"), apperr.ErrNotFound))
}

func TestReturnedTasksAreCopies(t *testing.T) {
	s := NewTaskService()
	assignee := "bob"
	task, _ := s.CreateTask(models.CreateTaskRequest{Title: "x", Tags: []string{"a"}, AssignedTo: &assignee})
	task.Title = "mutated"
	task.Tags[0] = "mutated"
	*task.AssignedTo = "mutated"
	assignee = "changed"

	got, _ := s.GetTask(task.ID)
	assert.Equal(t, "x", got.Title)
	assert.Equal(t, []string{"a"}, got.Tags)
	assert.Equal(t, "bob", *got.AssignedTo)

	got.Tags[0] = "again"
	again, _ := s.GetTask(task.ID)
	assert.Equal(t, []string{"a"}, again.Tags)

	list, _ := s.ListTasks(models.ListTasksQuery{PageSize: 100})
	for i := range list.Tasks {
		if len(list.Tasks[i].Tags) > 0 {
			list.Tasks[i].Tags[0] = "listed"
		}
	}
	final, _ := s.GetTask(task.ID)
	assert.Equal(t, []string{"a"}, final.Tags)
}
