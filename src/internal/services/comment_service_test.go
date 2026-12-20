package services

import (
	"errors"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apperr"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommentServiceLifecycle(t *testing.T) {
	ts := NewTaskService()
	cs := NewCommentService(ts)
	task, _ := ts.CreateTask(models.CreateTaskRequest{Title: "x"})

	c1, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: "one"})
	require.NoError(t, err)
	c2, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "b", Body: "two"})
	require.NoError(t, err)

	list, err := cs.ListComments(task.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, list.Total)
	assert.Equal(t, c1.ID, list.Comments[0].ID)

	require.NoError(t, cs.DeleteComment(task.ID, c1.ID))
	list, _ = cs.ListComments(task.ID)
	assert.Equal(t, 1, list.Total)
	assert.Equal(t, c2.ID, list.Comments[0].ID)
	assert.Error(t, cs.DeleteComment(task.ID, c1.ID))
}

func TestCommentServiceUnknownTask(t *testing.T) {
	cs := NewCommentService(NewTaskService())
	_, err := cs.ListComments("nope")
	assert.Error(t, err)
	_, err = cs.AddComment("nope", models.CreateCommentRequest{Author: "a", Body: "b"})
	assert.Error(t, err)
	assert.Error(t, cs.DeleteComment("nope", "x"))
}

func TestCommentErrorKinds(t *testing.T) {
	ts := NewTaskService()
	cs := NewCommentService(ts)
	_, err := cs.ListComments("nope")
	assert.True(t, errors.Is(err, apperr.ErrNotFound))
	task, _ := ts.CreateTask(models.CreateTaskRequest{Title: "x"})
	assert.True(t, errors.Is(cs.DeleteComment(task.ID, "nope"), apperr.ErrNotFound))
}

func TestAddCommentReturnsCopy(t *testing.T) {
	ts := NewTaskService()
	cs := NewCommentService(ts)
	task, _ := ts.CreateTask(models.CreateTaskRequest{Title: "x"})
	c, _ := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: "b"})
	c.Body = "mutated"
	list, _ := cs.ListComments(task.ID)
	assert.Equal(t, "b", list.Comments[0].Body)
}
