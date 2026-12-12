package services

import (
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommentService(t *testing.T) {
	ts := newEmptyService(t)
	task := mustCreate(t, ts, models.CreateTaskRequest{Title: "t"})
	cs := NewCommentService(ts)

	t.Run("list empty", func(t *testing.T) {
		res, err := cs.ListComments(task.ID)
		require.NoError(t, err)
		assert.Equal(t, 0, res.Total)
		assert.NotNil(t, res.Comments)
	})

	c1, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: "first"})
	require.NoError(t, err)
	c2, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "b", Body: "second"})
	require.NoError(t, err)
	assert.NotEmpty(t, c1.ID)
	assert.Equal(t, task.ID, c1.TaskID)
	assert.Equal(t, "a", c1.Author)

	res, err := cs.ListComments(task.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, res.Total)
	assert.Equal(t, c1.ID, res.Comments[0].ID)
	assert.Equal(t, c2.ID, res.Comments[1].ID)

	t.Run("delete", func(t *testing.T) {
		require.NoError(t, cs.DeleteComment(task.ID, c1.ID))
		res, err := cs.ListComments(task.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, res.Total)
		assert.ErrorContains(t, cs.DeleteComment(task.ID, c1.ID), "not found")
	})

	t.Run("unknown task", func(t *testing.T) {
		_, err := cs.ListComments("x")
		assert.ErrorContains(t, err, "not found")
		_, err = cs.AddComment("x", models.CreateCommentRequest{Author: "a", Body: "b"})
		assert.ErrorContains(t, err, "not found")
		assert.ErrorContains(t, cs.DeleteComment("x", "y"), "not found")
	})
}
