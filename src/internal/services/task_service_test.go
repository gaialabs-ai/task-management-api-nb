package services

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

func newTask(t *testing.T, s *TaskService, status models.TaskStatus) *models.Task {
	t.Helper()
	task, err := s.CreateTask(models.CreateTaskRequest{Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTaskStatus(task.ID, status); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestArchiveTask(t *testing.T) {
	tests := []struct {
		name    string
		status  models.TaskStatus
		wantErr error
	}{
		{"completed", models.TaskStatusCompleted, nil},
		{"cancelled", models.TaskStatusCancelled, nil},
		{"pending", models.TaskStatusPending, ErrTaskNotArchivable},
		{"in_progress", models.TaskStatusInProgress, ErrTaskNotArchivable},
		{"on_hold", models.TaskStatusOnHold, ErrTaskNotArchivable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := NewTaskService()
			task := newTask(t, s, tc.status)
			got, err := s.ArchiveTask(task.ID)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && (!got.Archived || got.ArchivedAt == nil) {
				t.Fatalf("not archived: %+v", got)
			}
			if tc.wantErr != nil && task.Archived {
				t.Fatal("open task was archived")
			}
		})
	}
}

func TestArchiveTaskNotFoundAndIdempotent(t *testing.T) {
	s := NewTaskService()
	if _, err := s.ArchiveTask("nope"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("err = %v", err)
	}
	task := newTask(t, s, models.TaskStatusCompleted)
	first, _ := s.ArchiveTask(task.ID)
	at := *first.ArchivedAt
	second, err := s.ArchiveTask(task.ID)
	if err != nil || !second.ArchivedAt.Equal(at) {
		t.Fatalf("not idempotent: %v %v", err, second.ArchivedAt)
	}
}

func TestSentinelErrors(t *testing.T) {
	s := NewTaskService()
	c := NewCommentService(s)
	task := newTask(t, s, models.TaskStatusPending)
	bad := models.TaskStatus("bogus")
	badPrio := models.TaskPriority("bogus")

	tests := []struct {
		name string
		err  error
		want error
	}{
		{"get", func() error { _, e := s.GetTask("x"); return e }(), ErrTaskNotFound},
		{"update", func() error { _, e := s.UpdateTask("x", models.UpdateTaskRequest{}); return e }(), ErrTaskNotFound},
		{"delete", s.DeleteTask("x"), ErrTaskNotFound},
		{"list comments", func() error { _, e := c.ListComments("x"); return e }(), ErrTaskNotFound},
		{"add comment", func() error { _, e := c.AddComment("x", models.CreateCommentRequest{}); return e }(), ErrTaskNotFound},
		{"delete comment task", c.DeleteComment("x", "y"), ErrTaskNotFound},
		{"delete comment", c.DeleteComment(task.ID, "y"), ErrCommentNotFound},
		{"invalid status", func() error { _, e := s.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &bad}); return e }(), ErrInvalidInput},
		{"invalid priority", func() error { _, e := s.UpdateTask(task.ID, models.UpdateTaskRequest{Priority: &badPrio}); return e }(), ErrInvalidInput},
		{"create invalid priority", func() error {
			_, e := s.CreateTask(models.CreateTaskRequest{Title: "t", Priority: "bogus"})
			return e
		}(), ErrInvalidInput},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if !errors.Is(tc.err, tc.want) {
				t.Fatalf("err = %v, want %v", tc.err, tc.want)
			}
		})
	}
}

func TestListAndSearchExcludeArchived(t *testing.T) {
	s := NewTaskService() // 2 samples
	task := newTask(t, s, models.TaskStatusCompleted)
	if _, err := s.ArchiveTask(task.ID); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		include bool
		want    int
	}{
		{"hidden", false, 2},
		{"included", true, 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := s.ListTasks(models.ListTasksQuery{PageSize: 1, IncludeArchived: tc.include})
			if err != nil || resp.TotalCount != tc.want {
				t.Fatalf("list total = %v err=%v, want %d", resp, err, tc.want)
			}
			sr := s.SearchTasks(models.SearchTasksQuery{Query: "t", PageSize: 100, IncludeArchived: tc.include})
			found := false
			for _, tk := range sr.Tasks {
				if tk.ID == task.ID {
					found = true
				}
			}
			if found != tc.include {
				t.Fatalf("archived task found in search = %v, want %v", found, tc.include)
			}
		})
	}
	if got := s.GetStats().Total; got != 3 {
		t.Fatalf("stats total = %d", got)
	}
}

func TestArchiveTaskConcurrent(t *testing.T) {
	s := NewTaskService()
	task := newTask(t, s, models.TaskStatusCompleted)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			got, err := s.ArchiveTask(task.ID)
			if err != nil {
				t.Error(err)
				return
			}
			if _, err := json.Marshal(got); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := s.UpdateTaskStatus(task.ID, models.TaskStatusCompleted); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

func TestSentinelErrorMessagesPreserved(t *testing.T) {
	svc := NewTaskService()
	_, err := svc.GetTask("nope")
	if !errors.Is(err, ErrTaskNotFound) || err.Error() != "task with ID nope not found" {
		t.Fatalf("unexpected error: %v", err)
	}
	err = newError(ErrInvalidInput, "invalid priority: %s", "x")
	if !errors.Is(err, ErrInvalidInput) || err.Error() != "invalid priority: x" {
		t.Fatalf("unexpected error: %v", err)
	}
}
