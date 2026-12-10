package services

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

// newTaskWithStatus creates a task with the given title and status.
func newTaskWithStatus(t *testing.T, s *TaskService, title string, status models.TaskStatus) *models.Task {
	t.Helper()
	task, err := s.CreateTask(models.CreateTaskRequest{Title: title})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if status != models.TaskStatusPending {
		if _, err := s.UpdateTaskStatus(task.ID, status); err != nil {
			t.Fatalf("UpdateTaskStatus: %v", err)
		}
	}
	return task
}

// taskIDs collects the IDs from a slice of tasks into a set.
func taskIDs(tasks []models.Task) map[string]bool {
	ids := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		ids[task.ID] = true
	}
	return ids
}

// TestArchiveTask covers success and error outcomes of ArchiveTask.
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

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewTaskService()
			task := newTaskWithStatus(t, s, "task "+tt.name, tt.status)

			got, err := s.ArchiveTask(task.ID)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if got != nil {
					t.Errorf("task = %+v, want nil on error", got)
				}
				stored, getErr := s.GetTask(task.ID)
				if getErr != nil {
					t.Fatalf("GetTask: %v", getErr)
				}
				if stored.Archived || stored.ArchivedAt != nil {
					t.Errorf("task archived despite error: %+v", stored)
				}
				return
			}

			if err != nil {
				t.Fatalf("ArchiveTask: %v", err)
			}
			if !got.Archived {
				t.Error("Archived = false")
			}
			if got.ArchivedAt == nil {
				t.Fatal("ArchivedAt is nil")
			}
			if got.Status != tt.status {
				t.Errorf("Status = %q, want %q (must be untouched)", got.Status, tt.status)
			}
		})
	}
}

// TestArchiveTaskNotFound verifies ErrTaskNotFound for an unknown id.
func TestArchiveTaskNotFound(t *testing.T) {
	s := NewTaskService()

	got, err := s.ArchiveTask("missing")
	if !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("err = %v, want ErrTaskNotFound", err)
	}
	if got != nil {
		t.Errorf("task = %+v, want nil", got)
	}
	if errors.Is(err, ErrTaskNotArchivable) {
		t.Error("not-found error must not match ErrTaskNotArchivable")
	}
}

// TestArchiveTaskIdempotent verifies a repeat archive is a no-op.
func TestArchiveTaskIdempotent(t *testing.T) {
	s := NewTaskService()
	task := newTaskWithStatus(t, s, "idempotent", models.TaskStatusCompleted)

	first, err := s.ArchiveTask(task.ID)
	if err != nil {
		t.Fatalf("first ArchiveTask: %v", err)
	}
	archivedAt := *first.ArchivedAt
	updatedAt := first.UpdatedAt

	time.Sleep(5 * time.Millisecond)

	second, err := s.ArchiveTask(task.ID)
	if err != nil {
		t.Fatalf("second ArchiveTask: %v", err)
	}
	if !second.Archived {
		t.Error("Archived = false after repeat archive")
	}
	if second.ArchivedAt == nil || !second.ArchivedAt.Equal(archivedAt) {
		t.Errorf("ArchivedAt changed: %v -> %v", archivedAt, second.ArchivedAt)
	}
	if !second.UpdatedAt.Equal(updatedAt) {
		t.Errorf("UpdatedAt changed: %v -> %v", updatedAt, second.UpdatedAt)
	}
}

// TestArchiveTaskUTC verifies ArchivedAt is recorded in UTC.
func TestArchiveTaskUTC(t *testing.T) {
	s := NewTaskService()
	task := newTaskWithStatus(t, s, "utc", models.TaskStatusCancelled)

	before := time.Now().Add(-time.Second)
	got, err := s.ArchiveTask(task.ID)
	if err != nil {
		t.Fatalf("ArchiveTask: %v", err)
	}
	if got.ArchivedAt == nil {
		t.Fatal("ArchivedAt is nil")
	}
	if got.ArchivedAt.Location() != time.UTC {
		t.Errorf("ArchivedAt location = %v, want UTC", got.ArchivedAt.Location())
	}
	if got.ArchivedAt.Before(before) || got.ArchivedAt.After(time.Now().Add(time.Second)) {
		t.Errorf("ArchivedAt = %v, not near now", got.ArchivedAt)
	}
}

// TestListTasksArchivedFiltering verifies ListTasks hides archived tasks
// unless IncludeArchived is set, and that other filters still apply.
func TestListTasksArchivedFiltering(t *testing.T) {
	s := NewTaskService()
	archived := newTaskWithStatus(t, s, "list archived", models.TaskStatusCompleted)
	active := newTaskWithStatus(t, s, "list active", models.TaskStatusPending)
	doneVisible := newTaskWithStatus(t, s, "list done visible", models.TaskStatusCompleted)

	if _, err := s.ArchiveTask(archived.ID); err != nil {
		t.Fatalf("ArchiveTask: %v", err)
	}

	tests := []struct {
		name        string
		query       models.ListTasksQuery
		wantPresent []string
		wantAbsent  []string
	}{
		{
			name:        "default hides archived",
			query:       models.ListTasksQuery{PageSize: 100},
			wantPresent: []string{active.ID, doneVisible.ID},
			wantAbsent:  []string{archived.ID},
		},
		{
			name:        "include archived",
			query:       models.ListTasksQuery{PageSize: 100, IncludeArchived: true},
			wantPresent: []string{active.ID, doneVisible.ID, archived.ID},
		},
		{
			name:        "status filter hides archived",
			query:       models.ListTasksQuery{PageSize: 100, Status: models.TaskStatusCompleted},
			wantPresent: []string{doneVisible.ID},
			wantAbsent:  []string{archived.ID, active.ID},
		},
		{
			name:        "status filter with include archived",
			query:       models.ListTasksQuery{PageSize: 100, Status: models.TaskStatusCompleted, IncludeArchived: true},
			wantPresent: []string{doneVisible.ID, archived.ID},
			wantAbsent:  []string{active.ID},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := s.ListTasks(tt.query)
			if err != nil {
				t.Fatalf("ListTasks: %v", err)
			}
			ids := taskIDs(resp.Tasks)
			for _, id := range tt.wantPresent {
				if !ids[id] {
					t.Errorf("task %s missing", id)
				}
			}
			for _, id := range tt.wantAbsent {
				if ids[id] {
					t.Errorf("task %s unexpectedly present", id)
				}
			}
			if resp.TotalCount != len(resp.Tasks) {
				t.Errorf("TotalCount = %d, want %d", resp.TotalCount, len(resp.Tasks))
			}
		})
	}
}

// TestSearchTasksArchivedFiltering verifies SearchTasks hides archived tasks
// unless IncludeArchived is set.
func TestSearchTasksArchivedFiltering(t *testing.T) {
	s := NewTaskService()
	archived := newTaskWithStatus(t, s, "zq9search archived", models.TaskStatusCompleted)
	active := newTaskWithStatus(t, s, "zq9search active", models.TaskStatusPending)

	if _, err := s.ArchiveTask(archived.ID); err != nil {
		t.Fatalf("ArchiveTask: %v", err)
	}

	resp := s.SearchTasks(models.SearchTasksQuery{Query: "zq9search", PageSize: 20})
	ids := taskIDs(resp.Tasks)
	if ids[archived.ID] {
		t.Error("archived task returned by default")
	}
	if !ids[active.ID] {
		t.Error("active task missing by default")
	}
	if resp.TotalCount != 1 {
		t.Errorf("TotalCount = %d, want 1", resp.TotalCount)
	}

	resp = s.SearchTasks(models.SearchTasksQuery{Query: "zq9search", PageSize: 20, IncludeArchived: true})
	ids = taskIDs(resp.Tasks)
	if !ids[archived.ID] || !ids[active.ID] {
		t.Errorf("expected both tasks with IncludeArchived, got %v", ids)
	}
	if resp.TotalCount != 2 {
		t.Errorf("TotalCount = %d, want 2", resp.TotalCount)
	}
}

// TestGetStatsIncludesArchived verifies archiving does not change stats.
func TestGetStatsIncludesArchived(t *testing.T) {
	s := NewTaskService()
	task := newTaskWithStatus(t, s, "stats", models.TaskStatusCompleted)

	before := s.GetStats()
	if _, err := s.ArchiveTask(task.ID); err != nil {
		t.Fatalf("ArchiveTask: %v", err)
	}
	after := s.GetStats()

	if before.Total != after.Total {
		t.Errorf("Total changed: %d -> %d", before.Total, after.Total)
	}
	if before.ByStatus[models.TaskStatusCompleted] != after.ByStatus[models.TaskStatusCompleted] {
		t.Errorf("completed count changed: %d -> %d",
			before.ByStatus[models.TaskStatusCompleted], after.ByStatus[models.TaskStatusCompleted])
	}
}

// TestArchiveTaskConcurrent hammers ArchiveTask, ListTasks and SearchTasks from
// many goroutines; it is intended to be run with -race.
func TestArchiveTaskConcurrent(t *testing.T) {
	const (
		numTasks   = 50
		numWorkers = 8
	)

	s := NewTaskService()
	ids := make([]string, 0, numTasks)
	for i := 0; i < numTasks; i++ {
		status := models.TaskStatusCompleted
		if i%2 == 1 {
			status = models.TaskStatusCancelled
		}
		task := newTaskWithStatus(t, s, fmt.Sprintf("zq9concurrent %d", i), status)
		ids = append(ids, task.ID)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, numWorkers*numTasks)

	// Several archivers all race to archive every task.
	for w := 0; w < numWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, id := range ids {
				task, err := s.ArchiveTask(id)
				if err != nil {
					errCh <- fmt.Errorf("ArchiveTask(%s): %w", id, err)
					continue
				}
				if !task.Archived || task.ArchivedAt == nil {
					errCh <- fmt.Errorf("task %s not archived after ArchiveTask", id)
				}
			}
		}()
	}

	// Readers list and search while archiving happens.
	for w := 0; w < numWorkers; w++ {
		wg.Add(1)
		go func(includeArchived bool) {
			defer wg.Done()
			for i := 0; i < numTasks; i++ {
				if _, err := s.ListTasks(models.ListTasksQuery{PageSize: 100, IncludeArchived: includeArchived}); err != nil {
					errCh <- fmt.Errorf("ListTasks: %w", err)
				}
				s.SearchTasks(models.SearchTasksQuery{Query: "zq9concurrent", PageSize: 100, IncludeArchived: includeArchived})
				s.GetStats()
			}
		}(w%2 == 0)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}

	// After all archivers finish, everything is archived and hidden by default.
	resp, err := s.ListTasks(models.ListTasksQuery{PageSize: 100})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	listed := taskIDs(resp.Tasks)
	for _, id := range ids {
		if listed[id] {
			t.Errorf("task %s still listed by default", id)
		}
	}

	search := s.SearchTasks(models.SearchTasksQuery{Query: "zq9concurrent", PageSize: 100, IncludeArchived: true})
	if search.TotalCount != numTasks {
		t.Errorf("TotalCount with include_archived = %d, want %d", search.TotalCount, numTasks)
	}
}
