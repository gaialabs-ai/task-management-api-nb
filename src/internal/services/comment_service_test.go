package services

import (
	"testing"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommentLifecycle(t *testing.T) {
	ts := newSvc()
	task := mustCreate(t, ts, models.CreateTaskRequest{Title: "x"})
	cs := NewCommentService(ts)

	first, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: "one"})
	require.NoError(t, err)
	second, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "b", Body: "two"})
	require.NoError(t, err)

	list, err := cs.ListComments(task.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, list.Total)
	assert.Equal(t, []string{first.ID, second.ID}, []string{list.Comments[0].ID, list.Comments[1].ID})

	// Returned slices are copies.
	list.Comments[0].Body = "mutated"
	again, _ := cs.ListComments(task.ID)
	assert.Equal(t, "one", again.Comments[0].Body)

	require.NoError(t, cs.DeleteComment(task.ID, first.ID))
	assert.ErrorIs(t, cs.DeleteComment(task.ID, first.ID), apperrors.ErrNotFound)
	again, _ = cs.ListComments(task.ID)
	assert.Equal(t, 1, again.Total)
	assert.Equal(t, second.ID, again.Comments[0].ID)
}

func TestCommentErrors(t *testing.T) {
	ts := newSvc()
	task := mustCreate(t, ts, models.CreateTaskRequest{Title: "x"})
	cs := NewCommentService(ts)

	_, err := cs.ListComments("missing")
	assert.ErrorIs(t, err, apperrors.ErrNotFound)
	_, err = cs.AddComment("missing", models.CreateCommentRequest{Author: "a", Body: "b"})
	assert.ErrorIs(t, err, apperrors.ErrNotFound)
	assert.ErrorIs(t, cs.DeleteComment("missing", "c"), apperrors.ErrNotFound)

	_, err = cs.AddComment(task.ID, models.CreateCommentRequest{Author: "", Body: "b"})
	assert.ErrorIs(t, err, apperrors.ErrValidation)
	_, err = cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: ""})
	assert.ErrorIs(t, err, apperrors.ErrValidation)

	empty, err := cs.ListComments(task.ID)
	require.NoError(t, err)
	assert.NotNil(t, empty.Comments)
	assert.Zero(t, empty.Total)
}

func TestMemoryCommentRepository_Get(t *testing.T) {
	r := NewMemoryCommentRepository()
	require.NoError(t, r.Save(models.Comment{ID: "c1", TaskID: "t1", Body: "hi"}))

	got, err := r.Get("t1", "c1")
	require.NoError(t, err)
	assert.Equal(t, "hi", got.Body)

	_, err = r.Get("t1", "missing")
	assert.ErrorIs(t, err, apperrors.ErrNotFound)
	_, err = r.Get("other", "c1")
	assert.ErrorIs(t, err, apperrors.ErrNotFound)
}
