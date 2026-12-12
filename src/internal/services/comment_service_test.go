package services

import (
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newCommentFixture(t *testing.T) (*CommentService, *models.Task) {
	t.Helper()
	ts := newEmptyService()
	task := mustCreate(t, ts, models.CreateTaskRequest{Title: "T"})
	return NewCommentService(ts), task
}

func TestAddComment(t *testing.T) {
	cs, task := newCommentFixture(t)
	c, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "amy", Body: "hello"})
	require.NoError(t, err)
	assert.NotEmpty(t, c.ID)
	assert.Equal(t, task.ID, c.TaskID)
	assert.Equal(t, "amy", c.Author)
	assert.Equal(t, "hello", c.Body)
	assert.False(t, c.CreatedAt.IsZero())
	assert.Equal(t, c.CreatedAt, c.UpdatedAt)

	t.Run("task not found", func(t *testing.T) {
		c, err := cs.AddComment("missing", models.CreateCommentRequest{Author: "a", Body: "b"})
		assert.Nil(t, c)
		assert.EqualError(t, err, "task with ID missing not found")
	})
}

func TestListComments(t *testing.T) {
	cs, task := newCommentFixture(t)

	t.Run("empty", func(t *testing.T) {
		res, err := cs.ListComments(task.ID)
		require.NoError(t, err)
		assert.Equal(t, 0, res.Total)
		assert.NotNil(t, res.Comments)
		assert.Empty(t, res.Comments)
	})

	t.Run("ordered by creation", func(t *testing.T) {
		for _, b := range []string{"first", "second", "third"} {
			_, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: b})
			require.NoError(t, err)
			time.Sleep(time.Millisecond)
		}
		res, err := cs.ListComments(task.ID)
		require.NoError(t, err)
		assert.Equal(t, 3, res.Total)
		assert.Equal(t, "first", res.Comments[0].Body)
		assert.Equal(t, "third", res.Comments[2].Body)
	})

	t.Run("task not found", func(t *testing.T) {
		res, err := cs.ListComments("missing")
		assert.Nil(t, res)
		assert.EqualError(t, err, "task with ID missing not found")
	})

	t.Run("comments isolated per task", func(t *testing.T) {
		other := mustCreate(t, cs.taskService, models.CreateTaskRequest{Title: "other"})
		res, err := cs.ListComments(other.ID)
		require.NoError(t, err)
		assert.Empty(t, res.Comments)
	})
}

func TestDeleteComment(t *testing.T) {
	cs, task := newCommentFixture(t)
	c1, _ := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: "1"})
	time.Sleep(time.Millisecond)
	c2, _ := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: "2"})

	require.NoError(t, cs.DeleteComment(task.ID, c1.ID))
	res, _ := cs.ListComments(task.ID)
	require.Len(t, res.Comments, 1)
	assert.Equal(t, c2.ID, res.Comments[0].ID)

	err := cs.DeleteComment(task.ID, c1.ID)
	assert.EqualError(t, err, "comment with ID "+c1.ID+" not found on task "+task.ID)

	err = cs.DeleteComment("missing", c2.ID)
	assert.EqualError(t, err, "task with ID missing not found")
}

func TestCommentServiceConcurrency(t *testing.T) {
	cs, task := newCommentFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := cs.AddComment(task.ID, models.CreateCommentRequest{Author: "a", Body: "b"})
			assert.NoError(t, err)
			_, _ = cs.ListComments(task.ID)
		}()
	}
	wg.Wait()
	res, _ := cs.ListComments(task.ID)
	assert.Equal(t, 20, res.Total)
}
