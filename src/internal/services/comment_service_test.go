package services

import (
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newCommentFixture(t *testing.T) (*CommentService, *models.Task) {
	ts := NewTaskServiceEmpty()
	return NewCommentService(ts), mustCreate(t, ts, models.CreateTaskRequest{Title: "task"})
}

func TestCommentService_AddListDelete(t *testing.T) {
	cs, task := newCommentFixture(t)

	empty, err := cs.ListComments(task.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, empty.Total)
	assert.NotNil(t, empty.Comments)

	c1, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "  ann ", Body: " first\n"})
	require.NoError(t, err)
	assert.NotEmpty(t, c1.ID)
	assert.Equal(t, task.ID, c1.TaskID)
	assert.Equal(t, "ann", c1.Author)
	assert.Equal(t, "first", c1.Body)
	time.Sleep(time.Millisecond)
	c2, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "bob", Body: "second"})
	require.NoError(t, err)

	list, err := cs.ListComments(task.ID)
	require.NoError(t, err)
	require.Equal(t, 2, list.Total)
	assert.Equal(t, c1.ID, list.Comments[0].ID)
	assert.Equal(t, c2.ID, list.Comments[1].ID)

	require.NoError(t, cs.DeleteComment(task.ID, c1.ID))
	list, _ = cs.ListComments(task.ID)
	require.Equal(t, 1, list.Total)
	assert.Equal(t, c2.ID, list.Comments[0].ID)

	err = cs.DeleteComment(task.ID, c1.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	var nf *NotFoundError
	require.ErrorAs(t, err, &nf)
	assert.Equal(t, "comment", nf.Resource)
}

func TestCommentService_Errors(t *testing.T) {
	cs, task := newCommentFixture(t)

	_, err := cs.ListComments("nope")
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = cs.AddComment("nope", models.CreateCommentRequest{Author: "a", Body: "b"})
	assert.ErrorIs(t, err, ErrNotFound)
	assert.ErrorIs(t, cs.DeleteComment("nope", "x"), ErrNotFound)

	for name, req := range map[string]models.CreateCommentRequest{
		"blank author": {Author: "  ", Body: "b"},
		"blank body":   {Author: "a", Body: "\t"},
		"empty":        {},
	} {
		_, err := cs.AddComment(task.ID, req)
		assert.ErrorIs(t, err, ErrValidation, name)
	}
}

func TestCommentService_IsolatedPerTask(t *testing.T) {
	ts := NewTaskServiceEmpty()
	cs := NewCommentService(ts)
	a := mustCreate(t, ts, models.CreateTaskRequest{Title: "a"})
	b := mustCreate(t, ts, models.CreateTaskRequest{Title: "b"})
	c, err := cs.AddComment(a.ID, models.CreateCommentRequest{Author: "x", Body: "y"})
	require.NoError(t, err)

	lb, _ := cs.ListComments(b.ID)
	assert.Equal(t, 0, lb.Total)
	// a comment cannot be deleted through another task
	assert.ErrorIs(t, cs.DeleteComment(b.ID, c.ID), ErrNotFound)
}

func TestErrors_Matching(t *testing.T) {
	assert.ErrorIs(t, newNotFound("task", "1"), ErrNotFound)
	assert.NotErrorIs(t, newNotFound("task", "1"), ErrValidation)
	assert.ErrorIs(t, newValidation("f", "m"), ErrValidation)
	assert.NotErrorIs(t, newValidation("f", "m"), ErrNotFound)
	assert.EqualError(t, newValidation("f", "m"), "invalid f: m")
}
