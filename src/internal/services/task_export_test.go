package services

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
)

func putTask(s *TaskService, id string, created time.Time, status models.TaskStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[id] = &models.Task{ID: id, Title: id, Status: status, Priority: models.TaskPriorityMedium, CreatedAt: created, UpdatedAt: created}
}

func TestListAllForExportOrderingAndTieBreak(t *testing.T) {
	s := newEmptyTaskService()
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	putTask(s, "c", base.Add(time.Hour), models.TaskStatusPending)
	putTask(s, "b", base, models.TaskStatusPending) // tie with "a"
	putTask(s, "a", base, models.TaskStatusPending)

	got, err := s.ListAllForExport(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, task := range got {
		ids = append(ids, task.ID)
	}
	if len(ids) != 3 || ids[0] != "a" || ids[1] != "b" || ids[2] != "c" {
		t.Errorf("order = %v, want [a b c]", ids)
	}
}

func TestListAllForExportStatusFilterAndValidation(t *testing.T) {
	s := newEmptyTaskService()
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	putTask(s, "a", base, models.TaskStatusPending)
	putTask(s, "b", base, models.TaskStatusCompleted)

	got, err := s.ListAllForExport(context.Background(), models.TaskStatusCompleted)
	if err != nil || len(got) != 1 || got[0].ID != "b" {
		t.Errorf("filtered = %+v, err = %v", got, err)
	}
	if _, err := s.ListAllForExport(context.Background(), "bogus"); !pagination.IsValidationError(err) {
		t.Errorf("want validation error, got %v", err)
	}
	empty, err := newEmptyTaskService().ListAllForExport(context.Background(), "")
	if err != nil || len(empty) != 0 {
		t.Errorf("empty store: %v %v", empty, err)
	}
}

func TestListAllForExportReturnsDeepCopies(t *testing.T) {
	s := newEmptyTaskService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "x", Tags: []string{"one"}, AssignedTo: strPtr("bob")})
	got, _ := s.ListAllForExport(context.Background(), "")
	var snap models.Task
	for _, g := range got {
		if g.ID == task.ID {
			snap = g
		}
	}
	snap.Tags[0] = "changed"
	*snap.AssignedTo = "mallory"
	again, _ := s.GetTask(context.Background(), task.ID)
	if again.Tags[0] != "one" || *again.AssignedTo != "bob" {
		t.Errorf("snapshot aliases stored task: %+v", again)
	}
}

func TestStatsZeroFilledAllStatuses(t *testing.T) {
	s := newEmptyTaskService()
	stats := s.GetStats(context.Background())
	for _, st := range []models.TaskStatus{models.TaskStatusPending, models.TaskStatusInProgress,
		models.TaskStatusCompleted, models.TaskStatusCancelled, models.TaskStatusOnHold} {
		if v, ok := stats.ByStatus[st]; !ok || v != 0 {
			t.Errorf("status %s missing or non-zero: %v", st, stats.ByStatus)
		}
	}
}

func TestStatsMixedAndDeleteReflected(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	a := mustCreate(t, s, models.CreateTaskRequest{Title: "a"})
	b := mustCreate(t, s, models.CreateTaskRequest{Title: "b"})
	mustCreate(t, s, models.CreateTaskRequest{Title: "c"})
	if _, err := s.UpdateTaskStatus(ctx, a.ID, models.TaskStatusInProgress); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTaskStatus(ctx, b.ID, models.TaskStatusCancelled); err != nil {
		t.Fatal(err)
	}
	st := s.GetStats(ctx)
	if st.Total != 3 || st.ByStatus[models.TaskStatusInProgress] != 1 || st.ByStatus[models.TaskStatusCancelled] != 1 || st.ByStatus[models.TaskStatusPending] != 1 {
		t.Errorf("mixed stats wrong: %+v", st)
	}
	if err := s.DeleteTask(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	st = s.GetStats(ctx)
	if st.Total != 2 || st.ByStatus[models.TaskStatusCancelled] != 0 {
		t.Errorf("delete not reflected: %+v", st)
	}
}

func TestStatsAndExportConcurrentAccess(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			task, err := s.CreateTask(ctx, models.CreateTaskRequest{Title: "t"})
			if err == nil {
				_, _ = s.UpdateTaskStatus(ctx, task.ID, models.TaskStatusCompleted)
			}
		}()
		go func() { defer wg.Done(); _ = s.GetStats(ctx) }()
		go func() { defer wg.Done(); _, _ = s.ListAllForExport(ctx, "") }()
	}
	wg.Wait()
	st := s.GetStats(ctx)
	if st.Total != 8 || st.ByStatus[models.TaskStatusCompleted] != 8 {
		t.Errorf("final stats: %+v", st)
	}
}
