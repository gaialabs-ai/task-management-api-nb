package services

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

func newCommentFixture(t *testing.T) (*CommentService, string) {
	t.Helper()
	ts := newEmptyTaskService()
	task := mustCreate(t, ts, models.CreateTaskRequest{Title: "with comments"})
	return NewCommentService(ts), task.ID
}

func TestAddComment(t *testing.T) {
	ctx := context.Background()
	cs, taskID := newCommentFixture(t)

	tests := []struct {
		name    string
		taskID  string
		req     models.CreateCommentRequest
		wantErr string
	}{
		{name: "ok", taskID: taskID, req: models.CreateCommentRequest{Author: "alice", Body: "hello"}},
		{name: "task not found", taskID: "nope", req: models.CreateCommentRequest{Author: "a", Body: "b"}, wantErr: "task with ID nope not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := cs.AddComment(ctx, tt.taskID, tt.req)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.ID == "" || c.TaskID != tt.taskID || c.Author != tt.req.Author || c.Body != tt.req.Body {
				t.Errorf("unexpected comment %+v", c)
			}
			if c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() {
				t.Errorf("timestamps must be set")
			}
		})
	}
}

func TestListComments(t *testing.T) {
	ctx := context.Background()
	cs, taskID := newCommentFixture(t)

	empty, err := cs.ListComments(ctx, taskID, models.ListCommentsQuery{})
	if err != nil || empty.Total != 0 || empty.Comments == nil || len(empty.Comments) != 0 {
		t.Fatalf("expected empty non-nil list, got %+v err %v", empty, err)
	}

	first, _ := cs.AddComment(ctx, taskID, models.CreateCommentRequest{Author: "a", Body: "first"})
	second, _ := cs.AddComment(ctx, taskID, models.CreateCommentRequest{Author: "b", Body: "second"})
	// Make ordering deterministic regardless of clock resolution.
	cs.comments[taskID][0].CreatedAt = time.Now().Add(-time.Hour)
	cs.comments[taskID][1].CreatedAt = time.Now()

	resp, err := cs.ListComments(ctx, taskID, models.ListCommentsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Total != 2 || resp.Comments[0].ID != first.ID || resp.Comments[1].ID != second.ID {
		t.Errorf("unexpected ordering: %+v", resp)
	}

	if _, err := cs.ListComments(ctx, "nope", models.ListCommentsQuery{}); err == nil || err.Error() != "task with ID nope not found" {
		t.Errorf("expected not found error, got %v", err)
	}
}

func TestDeleteComment(t *testing.T) {
	ctx := context.Background()
	cs, taskID := newCommentFixture(t)
	c, err := cs.AddComment(ctx, taskID, models.CreateCommentRequest{Author: "a", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		taskID    string
		commentID string
		wantErr   string
	}{
		{name: "task not found", taskID: "nope", commentID: c.ID, wantErr: "task with ID nope not found"},
		{name: "comment not found", taskID: taskID, commentID: "missing", wantErr: "comment with ID missing not found on task " + taskID},
		{name: "ok", taskID: taskID, commentID: c.ID},
		{name: "already deleted", taskID: taskID, commentID: c.ID, wantErr: "comment with ID " + c.ID + " not found on task " + taskID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := cs.DeleteComment(ctx, tt.taskID, tt.commentID)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}

	resp, _ := cs.ListComments(ctx, taskID, models.ListCommentsQuery{})
	if resp.Total != 0 {
		t.Errorf("expected no comments left, got %d", resp.Total)
	}
}

// TestCommentServiceConcurrency is intended to be run with -race.
func TestCommentServiceConcurrency(t *testing.T) {
	ctx := context.Background()
	cs, taskID := newCommentFixture(t)

	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				c, err := cs.AddComment(ctx, taskID, models.CreateCommentRequest{Author: "a", Body: "b"})
				if err != nil {
					t.Errorf("add: %v", err)
					return
				}
				id := c.ID
				if _, err := cs.ListComments(ctx, taskID, models.ListCommentsQuery{}); err != nil {
					t.Errorf("list: %v", err)
				}
				if i%2 == 0 {
					if err := cs.DeleteComment(ctx, taskID, id); err != nil {
						t.Errorf("delete: %v", err)
					}
				}
			}
		}()
	}
	wg.Wait()

	resp, err := cs.ListComments(ctx, taskID, models.ListCommentsQuery{})
	if err != nil || resp.Total != 8*10 {
		t.Errorf("total = %v (err %v), want 80", resp, err)
	}
}
