package services_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ctxWithBuffer(buf *bytes.Buffer, requestID string) context.Context {
	l := logging.NewLogger(buf, logging.Config{Level: slog.LevelDebug, Format: logging.FormatJSON})
	l = l.With("request_id", requestID)
	return logging.WithRequestID(logging.WithLogger(context.Background(), l), requestID)
}

func logRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &m), line)
		out = append(out, m)
	}
	return out
}

func find(recs []map[string]any, msg string) map[string]any {
	for _, r := range recs {
		if r["msg"] == msg {
			return r
		}
	}
	return nil
}

func TestServices_LogViaContextLogger(t *testing.T) {
	var buf bytes.Buffer
	ctx := ctxWithBuffer(&buf, "req-svc-1")
	ts := services.NewTaskService()
	cs := services.NewCommentService(ts)

	const (
		secretTitle   = "SECRET-TITLE-7c1d"
		secretDesc    = "SECRET-DESCRIPTION-5b2e"
		secretComment = "SECRET-COMMENT-BODY-8a4f"
		secretSearch  = "SECRET-SEARCH-TEXT-3d9c"
	)

	task, err := ts.CreateTask(ctx, models.CreateTaskRequest{Title: secretTitle, Description: secretDesc, Tags: []string{"a", "b"}})
	require.NoError(t, err)
	_, err = ts.GetTask(ctx, task.ID)
	require.NoError(t, err)
	_, err = ts.ListTasks(ctx, models.ListTasksQuery{PageSize: 10})
	require.NoError(t, err)
	_, err = ts.SearchTasks(ctx, models.SearchTasksQuery{Query: secretSearch, PageSize: 10})
	require.NoError(t, err)
	ts.GetStats(ctx)
	newTitle := secretTitle + "-updated"
	_, err = ts.UpdateTaskStatus(ctx, task.ID, models.TaskStatusCompleted)
	require.NoError(t, err)
	_, err = ts.UpdateTask(ctx, task.ID, models.UpdateTaskRequest{Title: &newTitle})
	require.NoError(t, err)
	c, err := cs.AddComment(ctx, task.ID, models.CreateCommentRequest{Author: "author-x", Body: secretComment})
	require.NoError(t, err)
	_, err = cs.ListComments(ctx, task.ID)
	require.NoError(t, err)
	require.NoError(t, cs.DeleteComment(ctx, task.ID, c.ID))
	require.NoError(t, ts.DeleteTask(ctx, task.ID))
	_, err = ts.GetTask(ctx, task.ID)
	require.Error(t, err)

	recs := logRecords(t, &buf)
	for _, r := range recs {
		assert.Equal(t, "req-svc-1", r["request_id"], "record: %v", r)
	}

	created := find(recs, "task created")
	require.NotNil(t, created)
	assert.Equal(t, task.ID, created["task_id"])
	assert.EqualValues(t, 2, created["tags_count"])
	assert.Equal(t, "INFO", created["level"])

	listed := find(recs, "tasks listed")
	require.NotNil(t, listed)
	assert.Equal(t, "DEBUG", listed["level"])
	assert.EqualValues(t, 3, listed["total_count"]) // 2 seeded + 1 created

	for _, msg := range []string{"task retrieved", "tasks searched", "task stats computed",
		"task updated", "comment added", "comments listed", "comment deleted", "task deleted", "task not found"} {
		assert.NotNil(t, find(recs, msg), "missing log %q", msg)
	}

	for _, secret := range []string{secretTitle, secretDesc, secretComment, secretSearch, "author-x"} {
		assert.NotContains(t, buf.String(), secret)
	}
}

func TestServices_WorkWithoutContextLogger(t *testing.T) {
	ts := services.NewTaskService()
	task, err := ts.CreateTask(context.Background(), models.CreateTaskRequest{Title: "t"})
	require.NoError(t, err)
	assert.NotEmpty(t, task.ID)
}

func TestUpdateTask_RejectionLogs(t *testing.T) {
	ts := services.NewTaskService()

	t.Run("not found", func(t *testing.T) {
		var buf bytes.Buffer
		ctx := ctxWithBuffer(&buf, "req-upd-nf")
		_, err := ts.UpdateTask(ctx, "missing-id", models.UpdateTaskRequest{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
		rec := find(logRecords(t, &buf), "task not found")
		require.NotNil(t, rec)
		assert.Equal(t, "DEBUG", rec["level"])
		assert.Equal(t, "missing-id", rec["task_id"])
		assert.Equal(t, "req-upd-nf", rec["request_id"])
	})

	task, err := ts.CreateTask(context.Background(), models.CreateTaskRequest{Title: "t"})
	require.NoError(t, err)

	t.Run("invalid status", func(t *testing.T) {
		var buf bytes.Buffer
		ctx := ctxWithBuffer(&buf, "req-upd-st")
		bad := models.TaskStatus("bogus")
		_, err := ts.UpdateTask(ctx, task.ID, models.UpdateTaskRequest{Status: &bad})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid status")
		rec := find(logRecords(t, &buf), "task update rejected")
		require.NotNil(t, rec)
		assert.Equal(t, "INFO", rec["level"])
		assert.Equal(t, "invalid_status", rec["reason"])
		assert.Equal(t, task.ID, rec["task_id"])
	})

	t.Run("invalid priority", func(t *testing.T) {
		var buf bytes.Buffer
		ctx := ctxWithBuffer(&buf, "req-upd-pr")
		bad := models.TaskPriority("bogus")
		_, err := ts.UpdateTask(ctx, task.ID, models.UpdateTaskRequest{Priority: &bad})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid priority")
		rec := find(logRecords(t, &buf), "task update rejected")
		require.NotNil(t, rec)
		assert.Equal(t, "invalid_priority", rec["reason"])
		assert.Equal(t, task.ID, rec["task_id"])
	})

	t.Run("description and priority applied", func(t *testing.T) {
		var buf bytes.Buffer
		ctx := ctxWithBuffer(&buf, "req-upd-ok")
		desc := "new desc"
		prio := models.TaskPriorityHigh
		got, err := ts.UpdateTask(ctx, task.ID, models.UpdateTaskRequest{Description: &desc, Priority: &prio})
		require.NoError(t, err)
		assert.Equal(t, desc, got.Description)
		assert.Equal(t, prio, got.Priority)
		assert.NotContains(t, buf.String(), desc)
	})
}
