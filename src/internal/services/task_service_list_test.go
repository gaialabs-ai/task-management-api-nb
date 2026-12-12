package services_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seededService(t *testing.T) *services.TaskService {
	t.Helper()
	s := services.NewTaskService()
	ctx := context.Background()
	all, err := s.ListTasks(ctx, models.ListTasksQuery{PageSize: 100})
	require.NoError(t, err)
	for _, task := range all.Tasks {
		require.NoError(t, s.DeleteTask(ctx, task.ID))
	}
	prios := []models.TaskPriority{models.TaskPriorityLow, models.TaskPriorityHigh, models.TaskPriorityHigh, models.TaskPriorityCritical, models.TaskPriorityMedium, models.TaskPriorityLow, models.TaskPriorityHigh}
	for i, p := range prios {
		req := models.CreateTaskRequest{Title: fmt.Sprintf("task %d", i), Description: "needle", Priority: p}
		if i%2 == 0 {
			d := time.Date(2030, 1, 1+i, 0, 0, 0, 0, time.UTC)
			req.DueDate = &d
		}
		_, err := s.CreateTask(ctx, req)
		require.NoError(t, err)
	}
	return s
}

func walk(t *testing.T, s *services.TaskService, order models.SortOrder, pageSize int) []models.Task {
	t.Helper()
	var out []models.Task
	token := ""
	for i := 0; i < 50; i++ {
		resp, err := s.ListTasks(context.Background(), models.ListTasksQuery{PageSize: pageSize, PageToken: token, SortOrder: order})
		require.NoError(t, err)
		out = append(out, resp.Tasks...)
		if resp.NextPageToken == "" {
			return out
		}
		token = resp.NextPageToken
	}
	t.Fatal("pagination did not terminate")
	return nil
}

func TestListTasksSortOrdersPaginateConsistently(t *testing.T) {
	s := seededService(t)
	orders := []models.SortOrder{
		models.SortOrderCreatedAtAsc, models.SortOrderCreatedAtDesc,
		models.SortOrderDueDateAsc, models.SortOrderDueDateDesc,
		models.SortOrderPriorityAsc, models.SortOrderPriorityDesc,
		"", "bogus",
	}
	for _, o := range orders {
		t.Run(string(o), func(t *testing.T) {
			full := walk(t, s, o, 100)
			paged := walk(t, s, o, 2)
			require.Len(t, full, 7)
			assert.Equal(t, full, paged)

			seen := map[string]bool{}
			for _, task := range paged {
				assert.False(t, seen[task.ID], "duplicate across pages")
				seen[task.ID] = true
			}
			switch o {
			case models.SortOrderCreatedAtDesc:
				for i := 1; i < len(full); i++ {
					assert.False(t, full[i].CreatedAt.After(full[i-1].CreatedAt))
				}
			case models.SortOrderPriorityAsc:
				for i := 1; i < len(full); i++ {
					assert.GreaterOrEqual(t, full[i].Priority.GetValue(), full[i-1].Priority.GetValue())
				}
			case models.SortOrderPriorityDesc:
				for i := 1; i < len(full); i++ {
					assert.LessOrEqual(t, full[i].Priority.GetValue(), full[i-1].Priority.GetValue())
				}
			case models.SortOrderDueDateAsc:
				// tasks without a due date sort last
				assert.NotNil(t, full[0].DueDate)
				assert.Nil(t, full[len(full)-1].DueDate)
			case models.SortOrderDueDateDesc:
				assert.Nil(t, full[len(full)-1].DueDate)
				assert.NotNil(t, full[0].DueDate)
			case "", "bogus", models.SortOrderCreatedAtAsc:
				assert.Equal(t, walk(t, s, models.SortOrderCreatedAtAsc, 100), full)
			}
		})
	}
}

func TestListTasksErrors(t *testing.T) {
	s := seededService(t)
	_, err := s.ListTasks(context.Background(), models.ListTasksQuery{Status: "nope"})
	var ve *models.ValidationError
	assert.True(t, errors.As(err, &ve))

	_, err = s.ListTasks(context.Background(), models.ListTasksQuery{PageToken: "garbage"})
	assert.True(t, errors.Is(err, pagination.ErrInvalidToken))
}

func TestSearchTasksPaginationAndErrors(t *testing.T) {
	s := seededService(t)
	ctx := context.Background()

	var all []models.Task
	token := ""
	for i := 0; i < 20; i++ {
		resp, err := s.SearchTasks(ctx, models.SearchTasksQuery{Query: "NEEDLE", PageSize: 3, PageToken: token})
		require.NoError(t, err)
		assert.Equal(t, 7, resp.TotalCount)
		all = append(all, resp.Tasks...)
		if resp.NextPageToken == "" {
			break
		}
		token = resp.NextPageToken
	}
	assert.Len(t, all, 7)

	// relevance: a title match outranks a description-only match
	_, err := s.CreateTask(ctx, models.CreateTaskRequest{Title: "needle title", Priority: models.TaskPriorityLow})
	require.NoError(t, err)
	resp, err := s.SearchTasks(ctx, models.SearchTasksQuery{Query: "needle", PageSize: 10})
	require.NoError(t, err)
	assert.Equal(t, "needle title", resp.Tasks[0].Title)

	none, err := s.SearchTasks(ctx, models.SearchTasksQuery{Query: "zzzz", PageSize: 10})
	require.NoError(t, err)
	assert.Empty(t, none.Tasks)
	assert.Equal(t, 0, none.TotalCount)

	_, err = s.SearchTasks(ctx, models.SearchTasksQuery{Query: "needle", PageSize: 10, PageToken: "garbage"})
	assert.True(t, errors.Is(err, pagination.ErrInvalidToken))
}
