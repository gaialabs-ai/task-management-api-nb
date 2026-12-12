package services

import (
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCharacterization_SeededVsEmpty(t *testing.T) {
	seeded := NewTaskService()
	resp, err := seeded.ListTasks(models.ListTasksQuery{PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, 2, resp.TotalCount)

	empty := NewTaskServiceEmpty()
	resp, err = empty.ListTasks(models.ListTasksQuery{PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, 0, resp.TotalCount)
}

func TestCharacterization_CreateAndStatusTransition(t *testing.T) {
	s := NewTaskServiceEmpty()
	task, err := s.CreateTask(models.CreateTaskRequest{Title: "x"})
	require.NoError(t, err)
	assert.Equal(t, models.TaskPriorityMedium, task.Priority)
	assert.Nil(t, task.CompletedAt)

	task, err = s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	assert.NotNil(t, task.CompletedAt)

	_, err = s.GetTask("nope")
	assert.EqualError(t, err, "task with ID nope not found")
}
