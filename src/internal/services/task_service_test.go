package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

// fakeNotifier records every assignment notification; safe for concurrent use.
type fakeNotifier struct {
	mu    sync.Mutex
	calls []models.Task
	err   error
}

func (f *fakeNotifier) NotifyTaskAssigned(task models.Task) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, task)
	return f.err
}

func (f *fakeNotifier) Calls() []models.Task {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]models.Task, len(f.calls))
	copy(out, f.calls)
	return out
}

// fixedNow is the clock used by tests that need deterministic time.
var fixedNow = time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)

// newTestService returns a service with a fake notifier and a fixed clock.
// The seeded sample tasks are kept unless clear is true.
func newTestService(t *testing.T, clear bool) (*TaskService, *fakeNotifier) {
	t.Helper()
	fake := &fakeNotifier{}
	s := NewTaskServiceWithNotifier(fake)
	s.now = func() time.Time { return fixedNow }
	if clear {
		s.tasks = make(map[string]*models.Task)
	}
	return s, fake
}

func timePtr(t time.Time) *time.Time { return &t }

// addTask inserts a task directly into the service's map.
func addTask(s *TaskService, id string, status models.TaskStatus, due *time.Time, created time.Time) *models.Task {
	task := &models.Task{
		ID:        id,
		Title:     "task " + id,
		Status:    status,
		Priority:  models.TaskPriorityMedium,
		Tags:      []string{},
		CreatedBy: "system",
		CreatedAt: created,
		UpdatedAt: created,
		DueDate:   due,
	}
	s.tasks[id] = task
	return task
}

func taskIDs(tasks []models.Task) []string {
	ids := make([]string, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	return ids
}

var allStatuses = []models.TaskStatus{
	models.TaskStatusPending,
	models.TaskStatusInProgress,
	models.TaskStatusCompleted,
	models.TaskStatusCancelled,
	models.TaskStatusOnHold,
}

func TestListOverdueTasks_FiltersByDueDateAndStatus(t *testing.T) {
	s, _ := newTestService(t, false)
	seeded := make(map[string]bool)
	for id := range s.tasks {
		seeded[id] = true
	}

	created := fixedNow.Add(-48 * time.Hour)
	past := timePtr(fixedNow.Add(-time.Hour))
	future := timePtr(fixedNow.Add(time.Hour))
	for i, status := range allStatuses {
		// Distinct past due dates so the expected order is unambiguous
		addTask(s, "past-"+string(status), status, timePtr(past.Add(time.Duration(i)*time.Minute)), created)
		addTask(s, "future-"+string(status), status, future, created)
		addTask(s, "nil-"+string(status), status, nil, created)
	}

	resp, err := s.ListOverdueTasks(models.OverdueTasksQuery{PageSize: 20})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"past-pending", "past-in_progress", "past-on_hold"}
	if got := taskIDs(resp.Tasks); !reflect.DeepEqual(got, want) {
		t.Fatalf("overdue ids = %v, want %v", got, want)
	}
	if resp.TotalCount != len(want) {
		t.Errorf("total_count = %d, want %d", resp.TotalCount, len(want))
	}
	if resp.NextPageToken != "" {
		t.Errorf("next_page_token = %q, want empty", resp.NextPageToken)
	}
	for _, task := range resp.Tasks {
		if seeded[task.ID] {
			t.Errorf("seeded sample task %s returned as overdue", task.ID)
		}
		if task.Status == models.TaskStatusCompleted || task.Status == models.TaskStatusCancelled {
			t.Errorf("terminal task %s (%s) returned as overdue", task.ID, task.Status)
		}
	}
}

func TestListOverdueTasks_ExcludesTerminalStatuses(t *testing.T) {
	tests := []struct {
		status models.TaskStatus
		want   bool
	}{
		{models.TaskStatusPending, true},
		{models.TaskStatusInProgress, true},
		{models.TaskStatusOnHold, true},
		{models.TaskStatusCompleted, false},
		{models.TaskStatusCancelled, false},
	}

	for _, tt := range tests {
		t.Run(string(tt.status), func(t *testing.T) {
			s, _ := newTestService(t, true)
			addTask(s, "t1", tt.status, timePtr(fixedNow.Add(-365*24*time.Hour)), fixedNow.Add(-400*24*time.Hour))

			resp, err := s.ListOverdueTasks(models.OverdueTasksQuery{PageSize: 20})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := len(resp.Tasks) == 1; got != tt.want {
				t.Errorf("overdue = %v, want %v (tasks: %v)", got, tt.want, taskIDs(resp.Tasks))
			}
		})
	}
}

func TestListOverdueTasks_Boundary(t *testing.T) {
	tests := []struct {
		name string
		due  time.Time
		want bool
	}{
		{"due equals now", fixedNow, false},
		{"due one nanosecond before now", fixedNow.Add(-time.Nanosecond), true},
		{"due one nanosecond after now", fixedNow.Add(time.Nanosecond), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := newTestService(t, true)
			addTask(s, "t1", models.TaskStatusPending, timePtr(tt.due), fixedNow.Add(-time.Hour))

			resp, err := s.ListOverdueTasks(models.OverdueTasksQuery{PageSize: 20})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := len(resp.Tasks) == 1; got != tt.want {
				t.Errorf("overdue = %v, want %v", got, tt.want)
			}
			if tt.want && resp.TotalCount != 1 || !tt.want && resp.TotalCount != 0 {
				t.Errorf("total_count = %d", resp.TotalCount)
			}
		})
	}
}

func TestListOverdueTasks_Ordering(t *testing.T) {
	s, _ := newTestService(t, true)
	base := fixedNow.Add(-10 * 24 * time.Hour)
	sameDue := base.Add(time.Hour)
	sameCreated := base.Add(-time.Hour)

	// Inserted in a scrambled order; map iteration is random anyway
	addTask(s, "latest", models.TaskStatusPending, timePtr(base.Add(5*time.Hour)), base.Add(-5*time.Hour))
	addTask(s, "tie-created-later", models.TaskStatusOnHold, timePtr(sameDue), base.Add(-30*time.Minute))
	addTask(s, "tie-b", models.TaskStatusInProgress, timePtr(sameDue), sameCreated)
	addTask(s, "earliest", models.TaskStatusInProgress, timePtr(base), base.Add(-time.Minute))
	addTask(s, "tie-a", models.TaskStatusPending, timePtr(sameDue), sameCreated)
	addTask(s, "tie-created-earlier", models.TaskStatusPending, timePtr(sameDue), base.Add(-2*time.Hour))

	want := []string{"earliest", "tie-created-earlier", "tie-a", "tie-b", "tie-created-later", "latest"}

	// Repeat to guard against map-iteration-dependent ordering
	for i := 0; i < 20; i++ {
		resp, err := s.ListOverdueTasks(models.OverdueTasksQuery{PageSize: 20})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := taskIDs(resp.Tasks); !reflect.DeepEqual(got, want) {
			t.Fatalf("iteration %d: order = %v, want %v", i, got, want)
		}
	}
}

func TestListOverdueTasks_Pagination(t *testing.T) {
	s, _ := newTestService(t, false)
	var want []string
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("od-%d", i)
		addTask(s, id, models.TaskStatusPending, timePtr(fixedNow.Add(-time.Duration(10-i)*time.Hour)), fixedNow.Add(-24*time.Hour))
		want = append(want, id)
	}

	tests := []struct {
		name      string
		query     models.OverdueTasksQuery
		wantIDs   []string
		wantToken string
	}{
		{"first page", models.OverdueTasksQuery{PageSize: 2}, want[0:2], "2"},
		{"second page", models.OverdueTasksQuery{PageSize: 2, PageToken: "2"}, want[2:4], "4"},
		{"last page", models.OverdueTasksQuery{PageSize: 2, PageToken: "4"}, want[4:5], ""},
		{"exact fit", models.OverdueTasksQuery{PageSize: 5}, want, ""},
		{"out of range token", models.OverdueTasksQuery{PageSize: 2, PageToken: "5"}, nil, ""},
		{"far out of range token", models.OverdueTasksQuery{PageSize: 2, PageToken: "1000"}, nil, ""},
		{"invalid token starts at zero", models.OverdueTasksQuery{PageSize: 2, PageToken: "abc"}, want[0:2], "2"},
		{"zero page size defaults to 20", models.OverdueTasksQuery{PageSize: 0}, want, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := s.ListOverdueTasks(tt.query)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantIDs == nil {
				if resp.Tasks != nil {
					t.Errorf("tasks = %v, want nil", taskIDs(resp.Tasks))
				}
			} else if got := taskIDs(resp.Tasks); !reflect.DeepEqual(got, tt.wantIDs) {
				t.Errorf("ids = %v, want %v", got, tt.wantIDs)
			}
			if resp.NextPageToken != tt.wantToken {
				t.Errorf("next_page_token = %q, want %q", resp.NextPageToken, tt.wantToken)
			}
			if resp.TotalCount != 5 {
				t.Errorf("total_count = %d, want 5", resp.TotalCount)
			}
		})
	}

	// Follow next_page_token until exhausted
	var collected []string
	token := ""
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
		resp, err := s.ListOverdueTasks(models.OverdueTasksQuery{PageSize: 2, PageToken: token})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		collected = append(collected, taskIDs(resp.Tasks)...)
		if resp.NextPageToken == "" {
			break
		}
		token = resp.NextPageToken
	}
	if !reflect.DeepEqual(collected, want) {
		t.Errorf("chained ids = %v, want %v", collected, want)
	}
}

func TestListOverdueTasks_SeededSampleDataNotOverdue(t *testing.T) {
	s, _ := newTestService(t, false)
	if len(s.tasks) == 0 {
		t.Fatal("expected seeded sample tasks")
	}

	resp, err := s.ListOverdueTasks(models.OverdueTasksQuery{PageSize: 20})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.TotalCount != 0 || len(resp.Tasks) != 0 {
		t.Errorf("got %d overdue tasks (total %d), want none", len(resp.Tasks), resp.TotalCount)
	}
}

func TestListOverdueTasks_ReturnsCopies(t *testing.T) {
	s, _ := newTestService(t, true)
	addTask(s, "t1", models.TaskStatusPending, timePtr(fixedNow.Add(-time.Hour)), fixedNow.Add(-2*time.Hour))

	resp, err := s.ListOverdueTasks(models.OverdueTasksQuery{PageSize: 20})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	resp.Tasks[0].Title = "mutated"
	if s.tasks["t1"].Title != "task t1" {
		t.Errorf("stored task was mutated through the response")
	}
}

func TestAssignTask_Success(t *testing.T) {
	s, fake := newTestService(t, true)
	created := fixedNow.Add(-24 * time.Hour)
	addTask(s, "t1", models.TaskStatusPending, nil, created)

	task, err := s.AssignTask("t1", "alice@example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if task.AssignedTo == nil || *task.AssignedTo != "alice@example.com" {
		t.Fatalf("assigned_to = %v, want alice@example.com", task.AssignedTo)
	}
	if !task.UpdatedAt.Equal(fixedNow) {
		t.Errorf("updated_at = %v, want %v", task.UpdatedAt, fixedNow)
	}
	if !task.CreatedAt.Equal(created) {
		t.Errorf("created_at changed to %v", task.CreatedAt)
	}

	stored := s.tasks["t1"]
	if stored.AssignedTo == nil || *stored.AssignedTo != "alice@example.com" {
		t.Errorf("stored assigned_to = %v", stored.AssignedTo)
	}
	if !stored.UpdatedAt.Equal(fixedNow) {
		t.Errorf("stored updated_at = %v, want %v", stored.UpdatedAt, fixedNow)
	}

	calls := fake.Calls()
	if len(calls) != 1 {
		t.Fatalf("notifier calls = %d, want 1", len(calls))
	}
	if calls[0].ID != "t1" || calls[0].AssignedTo == nil || *calls[0].AssignedTo != "alice@example.com" || !calls[0].UpdatedAt.Equal(fixedNow) {
		t.Errorf("notified with %+v, want the updated task", calls[0])
	}

	// The returned task is a copy, not the stored pointer
	task.Title = "mutated"
	if stored.Title == "mutated" {
		t.Error("AssignTask returned a pointer to the stored task")
	}
}

func TestAssignTask_UnknownID(t *testing.T) {
	s, fake := newTestService(t, false)

	task, err := s.AssignTask("does-not-exist", "alice@example.com")
	if err == nil {
		t.Fatal("expected an error for an unknown id")
	}
	if want := "task with ID does-not-exist not found"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
	if task != nil {
		t.Errorf("task = %+v, want nil", task)
	}
	if n := len(fake.Calls()); n != 0 {
		t.Errorf("notifier calls = %d, want 0", n)
	}
}

func TestAssignTask_NotifierErrorStillSucceeds(t *testing.T) {
	s, fake := newTestService(t, true)
	fake.err = errors.New("smtp unavailable")
	addTask(s, "t1", models.TaskStatusInProgress, nil, fixedNow.Add(-time.Hour))

	task, err := s.AssignTask("t1", "bob@example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if task.AssignedTo == nil || *task.AssignedTo != "bob@example.com" {
		t.Errorf("assigned_to = %v, want bob@example.com", task.AssignedTo)
	}
	if n := len(fake.Calls()); n != 1 {
		t.Errorf("notifier calls = %d, want 1", n)
	}
}

func TestAssignTask_ReassignAndTerminalStatus(t *testing.T) {
	tests := []struct {
		name   string
		status models.TaskStatus
	}{
		{"pending", models.TaskStatusPending},
		{"completed", models.TaskStatusCompleted},
		{"cancelled", models.TaskStatusCancelled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, fake := newTestService(t, true)
			addTask(s, "t1", tt.status, nil, fixedNow.Add(-time.Hour))

			for i := 0; i < 2; i++ {
				if _, err := s.AssignTask("t1", "carol@example.com"); err != nil {
					t.Fatalf("assignment %d: unexpected error: %v", i+1, err)
				}
			}
			if n := len(fake.Calls()); n != 2 {
				t.Errorf("notifier calls = %d, want 2", n)
			}
			if s.tasks["t1"].Status != tt.status {
				t.Errorf("status changed to %s", s.tasks["t1"].Status)
			}
		})
	}
}

func TestAssignTask_Concurrent(t *testing.T) {
	s, fake := newTestService(t, true)
	addTask(s, "t1", models.TaskStatusPending, nil, fixedNow.Add(-time.Hour))

	const workers = 20
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := s.AssignTask("t1", fmt.Sprintf("user%d@example.com", i)); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if n := len(fake.Calls()); n != workers {
		t.Errorf("notifier calls = %d, want %d", n, workers)
	}
}

func TestNewTaskServiceWithNotifier_NilFallsBackToLogNotifier(t *testing.T) {
	s := NewTaskServiceWithNotifier(nil)
	if _, ok := s.notifier.(LogNotifier); !ok {
		t.Fatalf("notifier = %T, want LogNotifier", s.notifier)
	}
	if s.now == nil {
		t.Fatal("clock not initialised")
	}

	var id string
	for k := range s.tasks {
		id = k
		break
	}
	if _, err := s.AssignTask(id, "erin@example.com"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNewTaskService_Defaults(t *testing.T) {
	s := NewTaskService()
	if _, ok := s.notifier.(LogNotifier); !ok {
		t.Errorf("notifier = %T, want LogNotifier", s.notifier)
	}
	if s.now == nil {
		t.Error("clock not initialised")
	}
	if len(s.tasks) != 2 {
		t.Errorf("seeded tasks = %d, want 2", len(s.tasks))
	}
}

// newListService returns a service holding n tasks with strictly increasing
// created_at, so SortOrderCreatedAtAsc gives the order lt-000, lt-001, ...
func newListService(t *testing.T, n int) (*TaskService, []string) {
	t.Helper()
	s, _ := newTestService(t, true)
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("lt-%03d", i)
		addTask(s, id, models.TaskStatusPending, nil, fixedNow.Add(time.Duration(i)*time.Second))
		ids = append(ids, id)
	}
	return s, ids
}

func TestListTasks_PaginationRegression(t *testing.T) {
	s, ids := newListService(t, 5)
	asc := models.SortOrderCreatedAtAsc

	tests := []struct {
		name      string
		query     models.ListTasksQuery
		wantIDs   []string
		wantToken string
	}{
		{"first page", models.ListTasksQuery{PageSize: 2, SortOrder: asc}, ids[0:2], "2"},
		{"second page", models.ListTasksQuery{PageSize: 2, PageToken: "2", SortOrder: asc}, ids[2:4], "4"},
		{"last page", models.ListTasksQuery{PageSize: 2, PageToken: "4", SortOrder: asc}, ids[4:5], ""},
		{"exact fit", models.ListTasksQuery{PageSize: 5, SortOrder: asc}, ids, ""},
		{"odd offset", models.ListTasksQuery{PageSize: 3, PageToken: "1", SortOrder: asc}, ids[1:4], "4"},
		{"out of range token", models.ListTasksQuery{PageSize: 2, PageToken: "5", SortOrder: asc}, nil, ""},
		{"far out of range token", models.ListTasksQuery{PageSize: 2, PageToken: "999", SortOrder: asc}, nil, ""},
		{"invalid token starts at zero", models.ListTasksQuery{PageSize: 2, PageToken: "abc", SortOrder: asc}, ids[0:2], "2"},
		{"zero page size defaults to 20", models.ListTasksQuery{PageSize: 0, SortOrder: asc}, ids, ""},
		{"negative page size defaults to 20", models.ListTasksQuery{PageSize: -3, SortOrder: asc}, ids, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := s.ListTasks(tt.query)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantIDs == nil {
				if resp.Tasks != nil {
					t.Errorf("tasks = %v, want nil", taskIDs(resp.Tasks))
				}
			} else if got := taskIDs(resp.Tasks); !reflect.DeepEqual(got, tt.wantIDs) {
				t.Errorf("ids = %v, want %v", got, tt.wantIDs)
			}
			if resp.NextPageToken != tt.wantToken {
				t.Errorf("next_page_token = %q, want %q", resp.NextPageToken, tt.wantToken)
			}
			if resp.TotalCount != 5 {
				t.Errorf("total_count = %d, want 5", resp.TotalCount)
			}
		})
	}
}

func TestListTasks_TokenChaining(t *testing.T) {
	s, ids := newListService(t, 7)

	var collected []string
	var tokens []string
	token := ""
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
		resp, err := s.ListTasks(models.ListTasksQuery{PageSize: 3, PageToken: token, SortOrder: models.SortOrderCreatedAtAsc})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.TotalCount != 7 {
			t.Errorf("total_count = %d, want 7", resp.TotalCount)
		}
		collected = append(collected, taskIDs(resp.Tasks)...)
		if resp.NextPageToken == "" {
			break
		}
		tokens = append(tokens, resp.NextPageToken)
		token = resp.NextPageToken
	}
	if !reflect.DeepEqual(collected, ids) {
		t.Errorf("chained ids = %v, want %v", collected, ids)
	}
	if want := []string{"3", "6"}; !reflect.DeepEqual(tokens, want) {
		t.Errorf("tokens = %v, want %v", tokens, want)
	}
}

func TestListTasks_PageSizeClamping(t *testing.T) {
	s, ids := newListService(t, 150)

	tests := []struct {
		name      string
		pageSize  int
		wantLen   int
		wantToken string
	}{
		{"zero defaults to 20", 0, 20, "20"},
		{"negative defaults to 20", -1, 20, "20"},
		{"within range", 50, 50, "50"},
		{"max", 100, 100, "100"},
		{"above max clamps to 100", 101, 100, "100"},
		{"far above max clamps to 100", 1000, 100, "100"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := s.ListTasks(models.ListTasksQuery{PageSize: tt.pageSize, SortOrder: models.SortOrderCreatedAtAsc})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(resp.Tasks) != tt.wantLen {
				t.Errorf("len = %d, want %d", len(resp.Tasks), tt.wantLen)
			}
			if got := taskIDs(resp.Tasks); !reflect.DeepEqual(got, ids[:tt.wantLen]) {
				t.Errorf("unexpected page contents")
			}
			if resp.NextPageToken != tt.wantToken {
				t.Errorf("next_page_token = %q, want %q", resp.NextPageToken, tt.wantToken)
			}
			if resp.TotalCount != 150 {
				t.Errorf("total_count = %d, want 150", resp.TotalCount)
			}
		})
	}
}

func TestListTasks_FiltersWithPagination(t *testing.T) {
	s, _ := newListService(t, 6)
	// Mark every other task as completed
	for i := 0; i < 6; i += 2 {
		s.tasks[fmt.Sprintf("lt-%03d", i)].Status = models.TaskStatusCompleted
	}

	resp, err := s.ListTasks(models.ListTasksQuery{PageSize: 2, Status: models.TaskStatusCompleted, SortOrder: models.SortOrderCreatedAtAsc})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"lt-000", "lt-002"}; !reflect.DeepEqual(taskIDs(resp.Tasks), want) {
		t.Errorf("ids = %v, want %v", taskIDs(resp.Tasks), want)
	}
	if resp.NextPageToken != "2" || resp.TotalCount != 3 {
		t.Errorf("next_page_token = %q total_count = %d, want \"2\" and 3", resp.NextPageToken, resp.TotalCount)
	}
}

func TestListTasks_EmptyPageJSON(t *testing.T) {
	tests := []struct {
		name  string
		n     int
		query models.ListTasksQuery
		want  string
	}{
		{"no tasks", 0, models.ListTasksQuery{PageSize: 20}, `{"tasks":null,"total_count":0}`},
		{"token past end", 2, models.ListTasksQuery{PageSize: 20, PageToken: "2"}, `{"tasks":null,"total_count":2}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := newListService(t, tt.n)
			resp, err := s.ListTasks(tt.query)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			body, err := json.Marshal(resp)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(body) != tt.want {
				t.Errorf("json = %s, want %s", body, tt.want)
			}
		})
	}
}

func TestListTasks_PageJSONShape(t *testing.T) {
	s, _ := newListService(t, 3)
	resp, err := s.ListTasks(models.ListTasksQuery{PageSize: 2, SortOrder: models.SortOrderCreatedAtAsc})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	body, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.HasSuffix(string(body), `],"next_page_token":"2","total_count":3}`) {
		t.Errorf("unexpected json tail: %s", body)
	}
}
