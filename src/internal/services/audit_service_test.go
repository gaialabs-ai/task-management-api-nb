package services

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/actor"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
)

func changeMap(e models.AuditEntry) map[string]models.FieldChange {
	m := map[string]models.FieldChange{}
	for _, c := range e.Changes {
		m[c.Field] = c
	}
	return m
}

func listAll(t *testing.T, a *AuditService, id string) []models.AuditEntry {
	t.Helper()
	resp, err := a.List(context.Background(), id, models.ListAuditQuery{PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Entries
}

func TestDiffTasks(t *testing.T) {
	base := func() *models.Task {
		return &models.Task{Title: "a", Description: "d", Status: models.TaskStatusPending,
			Priority: models.TaskPriorityMedium, Tags: []string{"x"}}
	}
	assignee := "bob"
	tests := []struct {
		name   string
		mutate func(*models.Task)
		want   []string
	}{
		{"no change", func(*models.Task) {}, nil},
		{"title", func(x *models.Task) { x.Title = "b" }, []string{"title"}},
		{"description", func(x *models.Task) { x.Description = "e" }, []string{"description"}},
		{"status", func(x *models.Task) { x.Status = models.TaskStatusOnHold }, []string{"status"}},
		{"priority", func(x *models.Task) { x.Priority = models.TaskPriorityHigh }, []string{"priority"}},
		{"tags changed", func(x *models.Task) { x.Tags = []string{"x", "y"} }, []string{"tags"}},
		{"tags same content", func(x *models.Task) { x.Tags = []string{"x"} }, nil},
		{"assigned set", func(x *models.Task) { x.AssignedTo = &assignee }, []string{"assigned_to"}},
		{"multiple", func(x *models.Task) { x.Title = "z"; x.Priority = models.TaskPriorityLow }, []string{"title", "priority"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o, n := base(), base()
			tc.mutate(n)
			got := diffTasks(o, n)
			var names []string
			for _, c := range got {
				names = append(names, c.Field)
			}
			if fmt.Sprint(names) != fmt.Sprint(tc.want) {
				t.Errorf("fields = %v, want %v", names, tc.want)
			}
		})
	}

	t.Run("old and new values", func(t *testing.T) {
		o, n := base(), base()
		n.Title = "new"
		c := diffTasks(o, n)[0]
		if c.OldValue != "a" || c.NewValue != "new" {
			t.Errorf("got %+v", c)
		}
	})
	t.Run("create reports set fields from nil", func(t *testing.T) {
		m := map[string]models.FieldChange{}
		for _, c := range diffTasks(nil, base()) {
			m[c.Field] = c
		}
		if c := m["title"]; c.OldValue != nil || c.NewValue != "a" {
			t.Errorf("title change = %+v", c)
		}
		if _, ok := m["assigned_to"]; ok {
			t.Error("unset assigned_to should not be reported on create")
		}
	})
	t.Run("delete reports old values to nil", func(t *testing.T) {
		m := map[string]models.FieldChange{}
		for _, c := range diffTasks(base(), nil) {
			m[c.Field] = c
		}
		if c := m["status"]; c.OldValue != "pending" || c.NewValue != nil {
			t.Errorf("status change = %+v", c)
		}
	})
}

func TestTaskServiceAuditLifecycle(t *testing.T) {
	s := newEmptyTaskService()
	ctx := actor.WithActor(logging.WithRequestID(context.Background(), "rid-1"), "alice")

	task, err := s.CreateTask(ctx, models.CreateTaskRequest{Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	title := "t2"
	if _, err := s.UpdateTask(ctx, task.ID, models.UpdateTaskRequest{Title: &title}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTaskStatus(actor.WithActor(ctx, "bob"), task.ID, models.TaskStatusCompleted); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}

	entries := listAll(t, s.audit, task.ID)
	wantActions := []models.AuditAction{models.AuditActionCreated, models.AuditActionUpdated, models.AuditActionStatusChanged, models.AuditActionDeleted}
	if len(entries) != len(wantActions) {
		t.Fatalf("got %d entries, want %d", len(entries), len(wantActions))
	}
	for i, e := range entries {
		if e.Action != wantActions[i] || e.TaskID != task.ID || e.RequestID != "rid-1" || e.ID == "" || e.Timestamp.IsZero() {
			t.Errorf("entry %d = %+v", i, e)
		}
	}
	if entries[0].Actor != "alice" || entries[2].Actor != "bob" {
		t.Errorf("actors = %q, %q", entries[0].Actor, entries[2].Actor)
	}
	if c := changeMap(entries[1])["title"]; c.OldValue != "t" || c.NewValue != "t2" {
		t.Errorf("update change = %+v", c)
	}
	sc := changeMap(entries[2])
	if sc["status"].OldValue != "pending" || sc["status"].NewValue != "completed" || sc["completed_at"].NewValue == nil {
		t.Errorf("status changes = %+v", sc)
	}
}

func TestAuditDefaultActorAndNoopUpdate(t *testing.T) {
	s := newEmptyTaskService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "t"})
	if _, err := s.UpdateTask(context.Background(), task.ID, models.UpdateTaskRequest{}); err != nil {
		t.Fatal(err)
	}
	entries := listAll(t, s.audit, task.ID)
	if len(entries) != 1 {
		t.Fatalf("no-op update must not be audited, got %d entries", len(entries))
	}
	if entries[0].Actor != "system" {
		t.Errorf("actor = %q, want system", entries[0].Actor)
	}
}

func TestAuditRejectedUpdateLeavesTaskAndAuditUntouched(t *testing.T) {
	s := newEmptyTaskService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "t"})
	title := "changed"
	bad := models.TaskPriority("bogus")
	if _, err := s.UpdateTask(context.Background(), task.ID, models.UpdateTaskRequest{Title: &title, Priority: &bad}); err == nil {
		t.Fatal("expected error")
	}
	got, _ := s.GetTask(context.Background(), task.ID)
	if got.Title != "t" {
		t.Errorf("title mutated by rejected update: %q", got.Title)
	}
	if n := len(listAll(t, s.audit, task.ID)); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
	if _, err := s.UpdateTaskStatus(context.Background(), task.ID, "bogus"); err == nil {
		t.Error("expected invalid status error")
	}
}

func TestAuditNilServiceIsSafe(t *testing.T) {
	s := &TaskService{tasks: map[string]*models.Task{}}
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "t"})
	if err := s.DeleteTask(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAuditPagination(t *testing.T) {
	a := NewAuditService()
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		a.Append(ctx, "task", models.AuditActionUpdated, nil)
	}
	a.Append(ctx, "other", models.AuditActionUpdated, nil)

	var got []string
	token := ""
	pages := 0
	for {
		resp, err := a.List(ctx, "task", models.ListAuditQuery{PageSize: 2, PageToken: token})
		if err != nil {
			t.Fatal(err)
		}
		if resp.Total != 5 {
			t.Errorf("total = %d", resp.Total)
		}
		for _, e := range resp.Entries {
			got = append(got, e.ID)
		}
		pages++
		if resp.NextPageToken == "" {
			break
		}
		token = resp.NextPageToken
	}
	if pages != 3 || len(got) != 5 {
		t.Errorf("pages=%d entries=%d", pages, len(got))
	}
	all := listAll(t, a, "task")
	for i := range all {
		if all[i].ID != got[i] {
			t.Fatal("pagination order differs from append order")
		}
	}

	if _, err := a.List(ctx, "task", models.ListAuditQuery{PageSize: 2, PageToken: "garbage"}); !pagination.IsValidationError(err) {
		t.Errorf("bad token err = %v", err)
	}
	if _, err := a.List(ctx, "other", models.ListAuditQuery{PageSize: 2, PageToken: token}); !pagination.IsValidationError(err) {
		t.Errorf("token reuse across tasks err = %v", err)
	}
	if _, err := a.List(ctx, "task", models.ListAuditQuery{PageSize: 1000}); !pagination.IsValidationError(err) {
		t.Errorf("page size err = %v", err)
	}
	if empty := listAll(t, a, "missing"); len(empty) != 0 {
		t.Error("expected no entries for unknown task")
	}
}

func TestAuditSlogOutput(t *testing.T) {
	var buf bytes.Buffer
	ctx := logging.WithLogger(context.Background(), logging.New("info", "json", &buf))
	ctx = actor.WithActor(ctx, "carol")
	s := newEmptyTaskService()
	task, err := s.CreateTask(ctx, models.CreateTaskRequest{Title: "secret title"})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{`"msg":"audit entry recorded"`, `"action":"created"`, `"actor":"carol"`, `"task_id":"` + task.ID + `"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret title") {
		t.Errorf("audit log must not include field values:\n%s", out)
	}
}

func TestAuditConcurrentMutations(t *testing.T) {
	s := newEmptyTaskService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "t"})
	const n = 50
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			title := fmt.Sprintf("t%d", i)
			_, _ = s.UpdateTask(context.Background(), task.ID, models.UpdateTaskRequest{Title: &title})
			_, _ = s.audit.List(context.Background(), task.ID, models.ListAuditQuery{PageSize: 10})
			_, _ = s.GetTask(context.Background(), task.ID)
		}(i)
	}
	wg.Wait()
	entries := listAll(t, s.audit, task.ID)
	if len(entries) < 2 {
		t.Fatalf("entries = %d", len(entries))
	}
	// Chain of old->new titles must be consistent with mutation order.
	prev := "t"
	for _, e := range entries[1:] {
		c := changeMap(e)["title"]
		if c.OldValue != prev {
			t.Fatalf("audit order inconsistent: old=%v want %v", c.OldValue, prev)
		}
		prev = c.NewValue.(string)
	}
}

func TestAuditSurvivesDeletion(t *testing.T) {
	s := newEmptyTaskService()
	task := mustCreate(t, s, models.CreateTaskRequest{Title: "t"})
	if err := s.DeleteTask(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	if !s.audit.Has(task.ID) || len(listAll(t, s.audit, task.ID)) != 2 {
		t.Error("audit entries must outlive the task")
	}
}
