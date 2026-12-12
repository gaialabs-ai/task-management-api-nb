package services

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
)

// newEmptyTaskService returns a service without the sample data.
func newEmptyTaskService() *TaskService {
	return &TaskService{tasks: make(map[string]*models.Task), audit: NewAuditService()}
}

func strPtr(s string) *string { return &s }

func mustCreate(t *testing.T, s *TaskService, req models.CreateTaskRequest) *models.Task {
	t.Helper()
	task, err := s.CreateTask(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateTask(%+v) error: %v", req, err)
	}
	return task
}

func TestNewTaskServiceSampleData(t *testing.T) {
	s := NewTaskService(NewAuditService())
	resp, err := s.ListTasks(context.Background(), models.ListTasksQuery{PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if resp.TotalCount != 2 || len(resp.Tasks) != 2 {
		t.Errorf("expected 2 sample tasks, got total=%d len=%d", resp.TotalCount, len(resp.Tasks))
	}
}

func TestCreateTask(t *testing.T) {
	ctx := context.Background()
	assignee := "alice"
	due := time.Now().Add(24 * time.Hour)

	tests := []struct {
		name         string
		req          models.CreateTaskRequest
		wantErr      bool
		wantPriority models.TaskPriority
	}{
		{name: "defaults priority to medium", req: models.CreateTaskRequest{Title: "a"}, wantPriority: models.TaskPriorityMedium},
		{name: "explicit priority", req: models.CreateTaskRequest{Title: "b", Priority: models.TaskPriorityCritical}, wantPriority: models.TaskPriorityCritical},
		{name: "with assignee tags and due date", req: models.CreateTaskRequest{Title: "c", AssignedTo: &assignee, Tags: []string{"x"}, DueDate: &due}, wantPriority: models.TaskPriorityMedium},
		{name: "invalid priority", req: models.CreateTaskRequest{Title: "d", Priority: "urgent"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newEmptyTaskService()
			task, err := s.CreateTask(ctx, tt.req)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				if resp, _ := s.ListTasks(ctx, models.ListTasksQuery{PageSize: 10}); resp.TotalCount != 0 {
					t.Errorf("invalid task must not be stored")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if task.ID == "" {
				t.Error("expected ID")
			}
			if task.Status != models.TaskStatusPending {
				t.Errorf("status = %s, want pending", task.Status)
			}
			if task.Priority != tt.wantPriority {
				t.Errorf("priority = %s, want %s", task.Priority, tt.wantPriority)
			}
			if task.Tags == nil {
				t.Error("tags should be non-nil")
			}
			if task.CreatedBy != "system" {
				t.Errorf("created_by = %s", task.CreatedBy)
			}
			if task.CreatedAt.IsZero() || task.UpdatedAt.IsZero() {
				t.Error("timestamps must be set")
			}
			got, err := s.GetTask(ctx, task.ID)
			if err != nil || got.Title != tt.req.Title {
				t.Errorf("GetTask after create: %v %v", got, err)
			}
		})
	}
}

func TestGetTask(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	created := mustCreate(t, s, models.CreateTaskRequest{Title: "find me"})

	tests := []struct {
		name    string
		id      string
		wantErr string
	}{
		{name: "existing", id: created.ID},
		{name: "missing", id: "nope", wantErr: "task with ID nope not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.GetTask(ctx, tt.id)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got.ID != tt.id {
				t.Fatalf("got %v, err %v", got, err)
			}
		})
	}
}

func TestListTasksFiltersAndPagination(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	alice, bob := "alice", "bob"
	mustCreate(t, s, models.CreateTaskRequest{Title: "one", Priority: models.TaskPriorityLow, Tags: []string{"a", "b"}, AssignedTo: &alice})
	mustCreate(t, s, models.CreateTaskRequest{Title: "two", Priority: models.TaskPriorityHigh, Tags: []string{"a"}, AssignedTo: &bob})
	t3 := mustCreate(t, s, models.CreateTaskRequest{Title: "three", Priority: models.TaskPriorityCritical, Tags: []string{"c"}})
	if _, err := s.UpdateTaskStatus(ctx, t3.ID, models.TaskStatusCompleted); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		query     models.ListTasksQuery
		wantTotal int
		wantLen   int
		wantNext  string

		wantNextSet bool
		wantErr     bool
	}{
		{name: "no filter", query: models.ListTasksQuery{PageSize: 20}, wantTotal: 3, wantLen: 3},
		{name: "status", query: models.ListTasksQuery{PageSize: 20, Status: models.TaskStatusCompleted}, wantTotal: 1, wantLen: 1},
		{name: "assigned_to", query: models.ListTasksQuery{PageSize: 20, AssignedTo: "alice"}, wantTotal: 1, wantLen: 1},
		{name: "single tag", query: models.ListTasksQuery{PageSize: 20, Tags: "a"}, wantTotal: 2, wantLen: 2},
		{name: "all tags required", query: models.ListTasksQuery{PageSize: 20, Tags: "a, b"}, wantTotal: 1, wantLen: 1},
		{name: "no match", query: models.ListTasksQuery{PageSize: 20, Tags: "zzz"}, wantTotal: 0, wantLen: 0},
		{name: "first page", query: models.ListTasksQuery{PageSize: 2}, wantTotal: 3, wantLen: 2, wantNextSet: true},
		{name: "legacy integer token rejected", query: models.ListTasksQuery{PageSize: 2, PageToken: "2"}, wantErr: true},
		{name: "garbage token rejected", query: models.ListTasksQuery{PageSize: 2, PageToken: "abc"}, wantErr: true},
		{name: "oversized page size rejected", query: models.ListTasksQuery{PageSize: 101}, wantErr: true},
		{name: "zero page size defaults", query: models.ListTasksQuery{}, wantTotal: 3, wantLen: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := s.ListTasks(ctx, tt.query)
			if tt.wantErr {
				if !pagination.IsValidationError(err) {
					t.Fatalf("err = %v, want validation error", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantNextSet != (resp.NextPageToken != "") {
				t.Errorf("next token set = %v, want %v", resp.NextPageToken != "", tt.wantNextSet)
			}
			if resp.TotalCount != tt.wantTotal || len(resp.Tasks) != tt.wantLen || (!tt.wantNextSet && resp.NextPageToken != tt.wantNext) {
				t.Errorf("got total=%d len=%d next=%q; want total=%d len=%d next=%q",
					resp.TotalCount, len(resp.Tasks), resp.NextPageToken, tt.wantTotal, tt.wantLen, tt.wantNext)
			}
		})
	}
}

func TestListTasksSorting(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	base := time.Now()
	mk := func(title string, p models.TaskPriority, created time.Time, due *time.Time) {
		task := mustCreate(t, s, models.CreateTaskRequest{Title: title, Priority: p, DueDate: due})
		s.tasks[task.ID].CreatedAt = created
	}
	d1 := base.Add(1 * time.Hour)
	d2 := base.Add(2 * time.Hour)
	mk("low-old", models.TaskPriorityLow, base.Add(-3*time.Hour), &d2)
	mk("crit-mid", models.TaskPriorityCritical, base.Add(-2*time.Hour), &d1)
	mk("med-new", models.TaskPriorityMedium, base.Add(-1*time.Hour), nil)

	tests := []struct {
		order models.SortOrder
		want  []string
	}{
		{models.SortOrderCreatedAtAsc, []string{"low-old", "crit-mid", "med-new"}},
		{models.SortOrderCreatedAtDesc, []string{"med-new", "crit-mid", "low-old"}},
		{models.SortOrderPriorityAsc, []string{"low-old", "med-new", "crit-mid"}},
		{models.SortOrderPriorityDesc, []string{"crit-mid", "med-new", "low-old"}},
		{models.SortOrderDueDateAsc, []string{"crit-mid", "low-old", "med-new"}},
		{models.SortOrderDueDateDesc, []string{"low-old", "crit-mid", "med-new"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.order), func(t *testing.T) {
			resp, err := s.ListTasks(ctx, models.ListTasksQuery{PageSize: 20, SortOrder: tt.order})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, task := range resp.Tasks {
				got = append(got, task.Title)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("order = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUpdateTask(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	created := mustCreate(t, s, models.CreateTaskRequest{Title: "orig", Description: "d"})

	newTitle := "renamed"
	completed := models.TaskStatusCompleted
	badStatus := models.TaskStatus("bogus")
	badPrio := models.TaskPriority("bogus")
	high := models.TaskPriority("high")

	tests := []struct {
		name    string
		id      string
		req     models.UpdateTaskRequest
		wantErr string
		check   func(t *testing.T, task *models.Task)
	}{
		{name: "not found", id: "nope", req: models.UpdateTaskRequest{Title: &newTitle}, wantErr: "task with ID nope not found"},
		{name: "invalid status", id: created.ID, req: models.UpdateTaskRequest{Status: &badStatus}, wantErr: "invalid status: bogus"},
		{name: "invalid priority", id: created.ID, req: models.UpdateTaskRequest{Priority: &badPrio}, wantErr: "invalid priority: bogus"},
		{name: "title and priority", id: created.ID, req: models.UpdateTaskRequest{Title: &newTitle, Priority: &high}, check: func(t *testing.T, task *models.Task) {
			if task.Title != "renamed" || task.Priority != models.TaskPriorityHigh {
				t.Errorf("unexpected task %+v", task)
			}
			if task.Description != "d" {
				t.Errorf("description should be unchanged")
			}
		}},
		{name: "completed sets completed_at", id: created.ID, req: models.UpdateTaskRequest{Status: &completed}, check: func(t *testing.T, task *models.Task) {
			if task.Status != models.TaskStatusCompleted || task.CompletedAt == nil {
				t.Errorf("expected completed with completed_at, got %+v", task)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task, err := s.UpdateTask(ctx, tt.id, tt.req)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, task)
		})
	}
}

func TestUpdateTaskStatus(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	created := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})

	task, err := s.UpdateTaskStatus(ctx, created.ID, models.TaskStatusInProgress)
	if err != nil || task.Status != models.TaskStatusInProgress {
		t.Fatalf("got %v, %v", task, err)
	}
	if _, err := s.UpdateTaskStatus(ctx, created.ID, "bogus"); err == nil {
		t.Error("expected error for invalid status")
	}
	if _, err := s.UpdateTaskStatus(ctx, "nope", models.TaskStatusCompleted); err == nil {
		t.Error("expected error for missing task")
	}
}

func TestDeleteTask(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	created := mustCreate(t, s, models.CreateTaskRequest{Title: "x"})

	if err := s.DeleteTask(ctx, created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetTask(ctx, created.ID); err == nil {
		t.Error("task should be gone")
	}
	if err := s.DeleteTask(ctx, created.ID); err == nil {
		t.Error("second delete should fail")
	}
}

func TestGetStats(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()

	empty := s.GetStats(ctx)
	if empty.Total != 0 || len(empty.ByStatus) != 5 || len(empty.ByPriority) != 4 {
		t.Errorf("empty stats should contain all keys zeroed: %+v", empty)
	}

	a := mustCreate(t, s, models.CreateTaskRequest{Title: "a", Priority: models.TaskPriorityHigh})
	mustCreate(t, s, models.CreateTaskRequest{Title: "b"})
	if _, err := s.UpdateTaskStatus(ctx, a.ID, models.TaskStatusOnHold); err != nil {
		t.Fatal(err)
	}

	stats := s.GetStats(ctx)
	if stats.Total != 2 || stats.ByStatus[models.TaskStatusOnHold] != 1 || stats.ByStatus[models.TaskStatusPending] != 1 ||
		stats.ByPriority[models.TaskPriorityHigh] != 1 || stats.ByPriority[models.TaskPriorityMedium] != 1 {
		t.Errorf("unexpected stats: %+v", stats)
	}
}

func TestSearchTasks(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	mustCreate(t, s, models.CreateTaskRequest{Title: "Write docs", Description: "plain", Tags: []string{"misc"}})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Other", Description: "needs DOCS review"})
	mustCreate(t, s, models.CreateTaskRequest{Title: "Third", Tags: []string{"docs-tag"}})

	tests := []struct {
		name      string
		query     models.SearchTasksQuery
		wantTotal int
		wantLen   int
		wantFirst string
	}{
		{name: "case insensitive across fields", query: models.SearchTasksQuery{Query: "DOCS", PageSize: 20}, wantTotal: 3, wantLen: 3, wantFirst: "Write docs"},
		{name: "limit", query: models.SearchTasksQuery{Query: "docs", PageSize: 1}, wantTotal: 3, wantLen: 1, wantFirst: "Write docs"},
		{name: "no match", query: models.SearchTasksQuery{Query: "zzz", PageSize: 20}, wantTotal: 0, wantLen: 0},
		{name: "zero page size defaults", query: models.SearchTasksQuery{Query: "other"}, wantTotal: 1, wantLen: 1, wantFirst: "Other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := s.SearchTasks(ctx, tt.query)
			if err != nil {
				t.Fatal(err)
			}
			if resp.TotalCount != tt.wantTotal || len(resp.Tasks) != tt.wantLen || resp.Query != tt.query.Query {
				t.Fatalf("got total=%d len=%d query=%q", resp.TotalCount, len(resp.Tasks), resp.Query)
			}
			if tt.wantFirst != "" && resp.Tasks[0].Title != tt.wantFirst {
				t.Errorf("first = %q, want %q", resp.Tasks[0].Title, tt.wantFirst)
			}
		})
	}
}

func TestTaskServiceLogsWithContextLogger(t *testing.T) {
	var buf bytes.Buffer
	l := logging.New("debug", "json", &buf)
	ctx := logging.WithLogger(context.Background(), l.With("request_id", "rid-1"))

	s := newEmptyTaskService()
	task, err := s.CreateTask(ctx, models.CreateTaskRequest{Title: "logged"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.GetTask(ctx, "missing")
	_ = s.DeleteTask(ctx, task.ID)

	out := buf.String()
	for _, want := range []string{`"msg":"task created"`, `"msg":"task not found"`, `"msg":"task deleted"`, `"request_id":"rid-1"`, `"task_id":"` + task.ID + `"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log output missing %s:\n%s", want, out)
		}
	}
}

// TestTaskServiceConcurrency is intended to be run with -race.
func TestTaskServiceConcurrency(t *testing.T) {
	ctx := context.Background()
	s := newEmptyTaskService()
	comments := NewCommentService(s)
	seed := mustCreate(t, s, models.CreateTaskRequest{Title: "seed", Tags: []string{"seed"}})
	seedID := seed.ID

	const workers = 8
	const iterations = 25

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				task, err := s.CreateTask(ctx, models.CreateTaskRequest{Title: fmt.Sprintf("w%d-%d", w, i)})
				if err != nil {
					t.Errorf("create: %v", err)
					return
				}
				id := task.ID

				if _, err := s.UpdateTaskStatus(ctx, id, models.TaskStatusInProgress); err != nil {
					t.Errorf("update status: %v", err)
				}
				if _, err := s.ListTasks(ctx, models.ListTasksQuery{PageSize: 10, SortOrder: models.SortOrderPriorityDesc}); err != nil {
					t.Errorf("list: %v", err)
				}
				_ = s.GetStats(ctx)
				_, _ = s.SearchTasks(ctx, models.SearchTasksQuery{Query: "w", PageSize: 5})

				if _, err := comments.AddComment(ctx, seedID, models.CreateCommentRequest{Author: "a", Body: "b"}); err != nil {
					t.Errorf("add comment: %v", err)
				}
				if _, err := comments.ListComments(ctx, seedID, models.ListCommentsQuery{}); err != nil {
					t.Errorf("list comments: %v", err)
				}

				if i%2 == 0 {
					if err := s.DeleteTask(ctx, id); err != nil {
						t.Errorf("delete: %v", err)
					}
				}
			}
		}(w)
	}
	wg.Wait()

	// Half of the created tasks were deleted; plus the seed.
	// Each worker deletes the tasks created on even iterations (ceil(n/2)).
	wantTotal := 1 + workers*(iterations-(iterations+1)/2)
	stats := s.GetStats(ctx)
	if stats.Total != wantTotal {
		t.Errorf("total = %d, want %d", stats.Total, wantTotal)
	}
	list, err := comments.ListComments(ctx, seedID, models.ListCommentsQuery{})
	if err != nil || list.Total != workers*iterations {
		t.Errorf("comments total = %v (err %v), want %d", list, err, workers*iterations)
	}
}
