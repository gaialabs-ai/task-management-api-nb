package services

import (
	"context"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
)

func ptrTime(t time.Time) *time.Time { return &t }

// pageAll walks every page of a query and returns the titles in order.
func pageAll(t *testing.T, s *TaskService, q models.ListTasksQuery) []string {
	t.Helper()
	var titles []string
	for i := 0; i < 50; i++ {
		resp, err := s.ListTasks(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range resp.Tasks {
			titles = append(titles, task.Title)
		}
		if resp.NextPageToken == "" {
			return titles
		}
		q.PageToken = resp.NextPageToken
	}
	t.Fatal("pagination did not terminate")
	return nil
}

func TestListTasksPagedOrderMatchesUnpaged(t *testing.T) {
	s := newEmptyTaskService()
	now := time.Now()
	prios := []models.TaskPriority{"low", "high", "low", "critical", "high", "medium"}
	for i, p := range prios {
		req := models.CreateTaskRequest{Title: string(rune('A' + i)), Priority: p}
		if i%2 == 0 {
			req.DueDate = ptrTime(now.Add(time.Duration(i) * time.Hour))
		}
		mustCreate(t, s, req)
	}
	orders := []models.SortOrder{"", models.SortOrderCreatedAtAsc, models.SortOrderCreatedAtDesc,
		models.SortOrderDueDateAsc, models.SortOrderDueDateDesc, models.SortOrderPriorityAsc, models.SortOrderPriorityDesc}
	for _, o := range orders {
		t.Run(string(o), func(t *testing.T) {
			all := pageAll(t, s, models.ListTasksQuery{PageSize: 100, SortOrder: o})
			for _, size := range []int{1, 2, 4} {
				got := pageAll(t, s, models.ListTasksQuery{PageSize: size, SortOrder: o})
				if len(got) != len(all) {
					t.Fatalf("size %d: %d items, want %d", size, len(got), len(all))
				}
				for i := range got {
					if got[i] != all[i] {
						t.Fatalf("size %d: order %v != %v", size, got, all)
					}
				}
			}
		})
	}
}

func TestListTasksDueDateNilLastAndPriorityTieBreak(t *testing.T) {
	s := newEmptyTaskService()
	now := time.Now()
	created := []*models.Task{
		mustCreate(t, s, models.CreateTaskRequest{Title: "nodue"}),
		mustCreate(t, s, models.CreateTaskRequest{Title: "late", DueDate: ptrTime(now.Add(48 * time.Hour))}),
		mustCreate(t, s, models.CreateTaskRequest{Title: "soon", DueDate: ptrTime(now.Add(time.Hour))}),
	}
	// Pin distinct creation times so the tie-break does not depend on clock resolution.
	s.mu.Lock()
	for i, task := range created {
		s.tasks[task.ID].CreatedAt = now.Add(time.Duration(i) * time.Minute)
	}
	s.mu.Unlock()

	for _, tt := range []struct {
		order models.SortOrder
		want  []string
	}{
		{models.SortOrderDueDateAsc, []string{"soon", "late", "nodue"}},
		{models.SortOrderDueDateDesc, []string{"late", "soon", "nodue"}},
	} {
		got := pageAll(t, s, models.ListTasksQuery{PageSize: 1, SortOrder: tt.order})
		if len(got) != 3 || got[0] != tt.want[0] || got[1] != tt.want[1] || got[2] != tt.want[2] {
			t.Errorf("%s: got %v, want %v", tt.order, got, tt.want)
		}
	}

	// Equal priority falls back to creation order.
	got := pageAll(t, s, models.ListTasksQuery{PageSize: 2, SortOrder: models.SortOrderPriorityDesc})
	if len(got) != 3 || got[0] != "nodue" || got[1] != "late" || got[2] != "soon" {
		t.Errorf("priority tie-break: %v", got)
	}
}

func TestListTasksFilterTable(t *testing.T) {
	s := newEmptyTaskService()
	mustCreate(t, s, models.CreateTaskRequest{Title: "a", Priority: "high"})
	mustCreate(t, s, models.CreateTaskRequest{Title: "b", Priority: "low"})
	// Backdate one task to exercise date ranges.
	old := mustCreate(t, s, models.CreateTaskRequest{Title: "old", Priority: "high"})
	s.mu.Lock()
	s.tasks[old.ID].CreatedAt = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	s.tasks[old.ID].UpdatedAt = time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC)
	s.mu.Unlock()

	tests := []struct {
		name  string
		query models.ListTasksQuery
		want  int
	}{
		{"priority high", models.ListTasksQuery{Priority: "high"}, 2},
		{"priority+created_after", models.ListTasksQuery{Priority: "high", CreatedAfter: "2021-01-01T00:00:00Z"}, 1},
		{"created_before inclusive", models.ListTasksQuery{CreatedBefore: "2020-01-01T00:00:00Z"}, 1},
		{"updated range", models.ListTasksQuery{UpdatedAfter: "2020-05-01T00:00:00Z", UpdatedBefore: "2020-07-01T00:00:00Z"}, 1},
		{"created_by system", models.ListTasksQuery{CreatedBy: "system"}, 3},
		{"created_by unknown", models.ListTasksQuery{CreatedBy: "bob"}, 0},
		{"offset timestamp", models.ListTasksQuery{CreatedBefore: "2020-01-01T01:00:00+01:00"}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := s.ListTasks(context.Background(), tt.query)
			if err != nil {
				t.Fatal(err)
			}
			if resp.TotalCount != tt.want {
				t.Errorf("total = %d, want %d", resp.TotalCount, tt.want)
			}
		})
	}

	for _, bad := range []models.ListTasksQuery{
		{Priority: "nope"},
		{CreatedAfter: "2020-01-01"},
		{UpdatedBefore: "x"},
		{CreatedAfter: "2022-01-01T00:00:00Z", CreatedBefore: "2021-01-01T00:00:00Z"},
		{UpdatedAfter: "2022-01-01T00:00:00Z", UpdatedBefore: "2021-01-01T00:00:00Z"},
	} {
		if _, err := s.ListTasks(context.Background(), bad); !pagination.IsValidationError(err) {
			t.Errorf("%+v: err = %v, want validation error", bad, err)
		}
	}
}

func TestSearchTasksPagingAndTieBreak(t *testing.T) {
	s := newEmptyTaskService()
	for i := 0; i < 5; i++ {
		mustCreate(t, s, models.CreateTaskRequest{Title: "match"})
	}
	ctx := context.Background()
	seen := map[string]bool{}
	q := models.SearchTasksQuery{Query: "match", PageSize: 2}
	for i := 0; i < 5; i++ {
		resp, err := s.SearchTasks(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range resp.Tasks {
			if seen[task.ID] {
				t.Fatalf("duplicate %s", task.ID)
			}
			seen[task.ID] = true
		}
		if resp.NextPageToken == "" {
			break
		}
		q.PageToken = resp.NextPageToken
	}
	if len(seen) != 5 {
		t.Errorf("saw %d, want 5", len(seen))
	}
	if _, err := s.SearchTasks(ctx, models.SearchTasksQuery{Query: "match", PageToken: "bad"}); !pagination.IsValidationError(err) {
		t.Errorf("err = %v", err)
	}
	if _, err := s.SearchTasks(ctx, models.SearchTasksQuery{Query: "match", PageSize: 500}); !pagination.IsValidationError(err) {
		t.Errorf("err = %v", err)
	}
}

func TestListCommentsPaging(t *testing.T) {
	ctx := context.Background()
	cs, taskID := newCommentFixture(t)
	for i := 0; i < 5; i++ {
		if _, err := cs.AddComment(ctx, taskID, models.CreateCommentRequest{Author: "a", Body: "b"}); err != nil {
			t.Fatal(err)
		}
	}
	q := models.ListCommentsQuery{PageSize: 2}
	var counts []int
	for i := 0; i < 5; i++ {
		resp, err := cs.ListComments(ctx, taskID, q)
		if err != nil {
			t.Fatal(err)
		}
		if resp.Total != 5 {
			t.Fatalf("total = %d", resp.Total)
		}
		counts = append(counts, len(resp.Comments))
		if resp.NextPageToken == "" {
			break
		}
		q.PageToken = resp.NextPageToken
	}
	if len(counts) != 3 || counts[0] != 2 || counts[1] != 2 || counts[2] != 1 {
		t.Errorf("page sizes = %v", counts)
	}
	if _, err := cs.ListComments(ctx, taskID, models.ListCommentsQuery{PageToken: "junk"}); !pagination.IsValidationError(err) {
		t.Errorf("err = %v", err)
	}
	if _, err := cs.ListComments(ctx, taskID, models.ListCommentsQuery{PageSize: -3}); !pagination.IsValidationError(err) {
		t.Errorf("err = %v", err)
	}
}

func TestDueDateLess(t *testing.T) {
	now := time.Now()
	early, late := now, now.Add(time.Hour)
	withDue := func(d *time.Time) *models.Task { return &models.Task{DueDate: d} }

	tests := []struct {
		name         string
		a, b         *models.Task
		asc          bool
		less, decide bool
	}{
		{"both nil", withDue(nil), withDue(nil), true, false, false},
		{"a nil sorts last", withDue(nil), withDue(&early), true, false, true},
		{"b nil sorts last", withDue(&early), withDue(nil), false, true, true},
		{"equal", withDue(&early), withDue(&early), true, false, false},
		{"asc earlier first", withDue(&early), withDue(&late), true, true, true},
		{"desc later first", withDue(&late), withDue(&early), false, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			less, decided := dueDateLess(tt.a, tt.b, tt.asc)
			if less != tt.less || decided != tt.decide {
				t.Errorf("got (%v,%v), want (%v,%v)", less, decided, tt.less, tt.decide)
			}
		})
	}
}
