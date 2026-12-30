package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

// fakeNotifier records every assignment notification; safe for concurrent use.
type fakeNotifier struct {
	mu    sync.Mutex
	calls []models.Task
}

func (f *fakeNotifier) NotifyTaskAssigned(task models.Task) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, task)
	return nil
}

func (f *fakeNotifier) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeNotifier) Last() models.Task {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func setupRouter(t *testing.T) (*gin.Engine, *services.TaskService, *fakeNotifier) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	fake := &fakeNotifier{}
	svc := services.NewTaskServiceWithNotifier(fake)
	r := gin.New()
	NewHandler(svc).RegisterRoutes(r)
	return r, svc, fake
}

func doRequest(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v interface{}) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

// createTask creates a task through the service and optionally sets its status.
func createTask(t *testing.T, svc *services.TaskService, title string, due *time.Time, status models.TaskStatus) *models.Task {
	t.Helper()
	task, err := svc.CreateTask(models.CreateTaskRequest{Title: title, DueDate: due})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if status != "" && status != models.TaskStatusPending {
		task, err = svc.UpdateTask(task.ID, models.UpdateTaskRequest{Status: &status})
		if err != nil {
			t.Fatalf("update task status: %v", err)
		}
	}
	return task
}

func dueAt(year int, day int) *time.Time {
	d := time.Date(year, time.January, day, 0, 0, 0, 0, time.UTC)
	return &d
}

// seedOverdue creates a mix of tasks and returns the ids expected from
// GET /tasks/overdue in order.
func seedOverdue(t *testing.T, svc *services.TaskService) []string {
	t.Helper()
	// Overdue, created out of due-date order
	c := createTask(t, svc, "overdue c", dueAt(2001, 3), models.TaskStatusOnHold)
	a := createTask(t, svc, "overdue a", dueAt(2001, 1), models.TaskStatusPending)
	b := createTask(t, svc, "overdue b", dueAt(2001, 2), models.TaskStatusInProgress)
	// Not overdue
	createTask(t, svc, "past completed", dueAt(2000, 1), models.TaskStatusCompleted)
	createTask(t, svc, "past cancelled", dueAt(2000, 2), models.TaskStatusCancelled)
	createTask(t, svc, "future", dueAt(2999, 1), models.TaskStatusPending)
	createTask(t, svc, "no due date", nil, models.TaskStatusPending)
	return []string{a.ID, b.ID, c.ID}
}

func ids(tasks []models.Task) []string {
	out := make([]string, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, task.ID)
	}
	return out
}

func TestListOverdueTasks_FilteredAndSorted(t *testing.T) {
	r, svc, _ := setupRouter(t)
	want := seedOverdue(t, svc)

	w := doRequest(r, http.MethodGet, "/api/v1/tasks/overdue", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", w.Code, w.Body.String())
	}

	var resp models.ListTasksResponse
	decode(t, w, &resp)
	if got := ids(resp.Tasks); !reflect.DeepEqual(got, want) {
		t.Errorf("ids = %v, want %v", got, want)
	}
	if resp.TotalCount != 3 {
		t.Errorf("total_count = %d, want 3", resp.TotalCount)
	}
	if resp.NextPageToken != "" {
		t.Errorf("next_page_token = %q, want empty", resp.NextPageToken)
	}
	if strings.Contains(w.Body.String(), "next_page_token") {
		t.Errorf("next_page_token should be omitted on the last page: %s", w.Body.String())
	}
}

func TestListOverdueTasks_NotMatchedAsID(t *testing.T) {
	r, _, _ := setupRouter(t)

	// Only seeded sample data (no due dates): still 200 from the overdue
	// handler, not a 404 from getTask treating "overdue" as an id.
	w := doRequest(r, http.MethodGet, "/api/v1/tasks/overdue", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", w.Code, w.Body.String())
	}

	var resp models.ListTasksResponse
	decode(t, w, &resp)
	if resp.TotalCount != 0 || len(resp.Tasks) != 0 {
		t.Errorf("got %d tasks (total %d), want none", len(resp.Tasks), resp.TotalCount)
	}
	if strings.Contains(w.Body.String(), "NOT_FOUND") {
		t.Errorf("overdue route handled as /:id: %s", w.Body.String())
	}
}

func TestListOverdueTasks_ValidationErrors(t *testing.T) {
	r, _, _ := setupRouter(t)

	for _, q := range []string{"page_size=0", "page_size=101", "page_size=-1", "page_size=abc"} {
		t.Run(q, func(t *testing.T) {
			w := doRequest(r, http.MethodGet, "/api/v1/tasks/overdue?"+q, "")
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body %s", w.Code, w.Body.String())
			}
			var resp models.ErrorResponse
			decode(t, w, &resp)
			if resp.Error.Code != "VALIDATION_ERROR" {
				t.Errorf("code = %q, want VALIDATION_ERROR", resp.Error.Code)
			}
			if resp.Error.Message == "" {
				t.Error("expected an error message")
			}
		})
	}
}

func TestListOverdueTasks_PageSizeBoundsAccepted(t *testing.T) {
	r, _, _ := setupRouter(t)

	for _, q := range []string{"page_size=1", "page_size=100"} {
		w := doRequest(r, http.MethodGet, "/api/v1/tasks/overdue?"+q, "")
		if w.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200; body %s", q, w.Code, w.Body.String())
		}
	}
}

func TestListOverdueTasks_Pagination(t *testing.T) {
	r, svc, _ := setupRouter(t)
	want := seedOverdue(t, svc)

	w := doRequest(r, http.MethodGet, "/api/v1/tasks/overdue?page_size=2", "")
	if w.Code != http.StatusOK {
		t.Fatalf("page 1 status = %d; body %s", w.Code, w.Body.String())
	}
	var page1 models.ListTasksResponse
	decode(t, w, &page1)
	if got := ids(page1.Tasks); !reflect.DeepEqual(got, want[:2]) {
		t.Errorf("page 1 ids = %v, want %v", got, want[:2])
	}
	if page1.NextPageToken != "2" || page1.TotalCount != 3 {
		t.Errorf("page 1 token = %q total = %d, want \"2\" and 3", page1.NextPageToken, page1.TotalCount)
	}

	w = doRequest(r, http.MethodGet, "/api/v1/tasks/overdue?page_size=2&page_token="+page1.NextPageToken, "")
	if w.Code != http.StatusOK {
		t.Fatalf("page 2 status = %d; body %s", w.Code, w.Body.String())
	}
	var page2 models.ListTasksResponse
	decode(t, w, &page2)
	if got := ids(page2.Tasks); !reflect.DeepEqual(got, want[2:]) {
		t.Errorf("page 2 ids = %v, want %v", got, want[2:])
	}
	if page2.NextPageToken != "" || page2.TotalCount != 3 {
		t.Errorf("page 2 token = %q total = %d, want empty and 3", page2.NextPageToken, page2.TotalCount)
	}

	w = doRequest(r, http.MethodGet, "/api/v1/tasks/overdue?page_size=2&page_token=50", "")
	if w.Code != http.StatusOK {
		t.Fatalf("out-of-range status = %d; body %s", w.Code, w.Body.String())
	}
	var empty models.ListTasksResponse
	decode(t, w, &empty)
	if len(empty.Tasks) != 0 || empty.TotalCount != 3 || empty.NextPageToken != "" {
		t.Errorf("out-of-range page = %+v", empty)
	}
}

func TestAssignTask_Success(t *testing.T) {
	r, svc, fake := setupRouter(t)
	task := createTask(t, svc, "assign me", nil, models.TaskStatusPending)
	before := task.UpdatedAt

	w := doRequest(r, http.MethodPost, "/api/v1/tasks/"+task.ID+"/assign", `{"assigned_to":"alice@example.com"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", w.Code, w.Body.String())
	}

	var got models.Task
	decode(t, w, &got)
	if got.ID != task.ID {
		t.Errorf("id = %q, want %q", got.ID, task.ID)
	}
	if got.AssignedTo == nil || *got.AssignedTo != "alice@example.com" {
		t.Errorf("assigned_to = %v, want alice@example.com", got.AssignedTo)
	}
	if got.UpdatedAt.Before(before) {
		t.Errorf("updated_at = %v, before original %v", got.UpdatedAt, before)
	}

	if n := fake.Count(); n != 1 {
		t.Fatalf("notifier calls = %d, want 1", n)
	}
	if last := fake.Last(); last.ID != task.ID || last.AssignedTo == nil || *last.AssignedTo != "alice@example.com" {
		t.Errorf("notified with %+v", last)
	}

	// The assignment is persisted
	w = doRequest(r, http.MethodGet, "/api/v1/tasks/"+task.ID, "")
	var stored models.Task
	decode(t, w, &stored)
	if stored.AssignedTo == nil || *stored.AssignedTo != "alice@example.com" {
		t.Errorf("stored assigned_to = %v", stored.AssignedTo)
	}
}

func TestAssignTask_ValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"invalid email", `{"assigned_to":"not-an-email"}`},
		{"missing field", `{}`},
		{"empty string", `{"assigned_to":""}`},
		{"malformed json", `{"assigned_to":`},
		{"wrong type", `{"assigned_to":42}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, svc, fake := setupRouter(t)
			task := createTask(t, svc, "assign me", nil, models.TaskStatusPending)

			w := doRequest(r, http.MethodPost, "/api/v1/tasks/"+task.ID+"/assign", tt.body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body %s", w.Code, w.Body.String())
			}
			var resp models.ErrorResponse
			decode(t, w, &resp)
			if resp.Error.Code != "VALIDATION_ERROR" {
				t.Errorf("code = %q, want VALIDATION_ERROR", resp.Error.Code)
			}
			if n := fake.Count(); n != 0 {
				t.Errorf("notifier calls = %d, want 0", n)
			}

			stored, err := svc.GetTask(task.ID)
			if err != nil {
				t.Fatalf("get task: %v", err)
			}
			if stored.AssignedTo != nil {
				t.Errorf("task was assigned despite validation error: %v", *stored.AssignedTo)
			}
		})
	}
}

func TestAssignTask_NotFound(t *testing.T) {
	r, _, fake := setupRouter(t)

	w := doRequest(r, http.MethodPost, "/api/v1/tasks/does-not-exist/assign", `{"assigned_to":"alice@example.com"}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body %s", w.Code, w.Body.String())
	}
	var resp models.ErrorResponse
	decode(t, w, &resp)
	if resp.Error.Code != "NOT_FOUND" {
		t.Errorf("code = %q, want NOT_FOUND", resp.Error.Code)
	}
	if want := "task with ID does-not-exist not found"; resp.Error.Message != want {
		t.Errorf("message = %q, want %q", resp.Error.Message, want)
	}
	if n := fake.Count(); n != 0 {
		t.Errorf("notifier calls = %d, want 0", n)
	}
}

func TestGetTask_Smoke(t *testing.T) {
	r, svc, _ := setupRouter(t)
	task := createTask(t, svc, "smoke", nil, models.TaskStatusPending)

	w := doRequest(r, http.MethodGet, "/api/v1/tasks/"+task.ID, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", w.Code, w.Body.String())
	}
	var got models.Task
	decode(t, w, &got)
	if got.ID != task.ID || got.Title != "smoke" || got.Status != models.TaskStatusPending {
		t.Errorf("got %+v", got)
	}

	w = doRequest(r, http.MethodGet, "/api/v1/tasks/does-not-exist", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown id status = %d, want 404", w.Code)
	}
	var errResp models.ErrorResponse
	decode(t, w, &errResp)
	if errResp.Error.Code != "NOT_FOUND" {
		t.Errorf("code = %q, want NOT_FOUND", errResp.Error.Code)
	}
}

func TestListTasks_Smoke(t *testing.T) {
	r, svc, _ := setupRouter(t)
	createTask(t, svc, "smoke", nil, models.TaskStatusPending)

	w := doRequest(r, http.MethodGet, "/api/v1/tasks", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", w.Code, w.Body.String())
	}
	var resp models.ListTasksResponse
	decode(t, w, &resp)
	// Two seeded sample tasks plus the one created above
	if resp.TotalCount != 3 || len(resp.Tasks) != 3 {
		t.Errorf("total_count = %d, len = %d, want 3", resp.TotalCount, len(resp.Tasks))
	}

	w = doRequest(r, http.MethodGet, "/api/v1/tasks?page_size=1&sort_order=created_at_asc", "")
	if w.Code != http.StatusOK {
		t.Fatalf("paged status = %d; body %s", w.Code, w.Body.String())
	}
	decode(t, w, &resp)
	if len(resp.Tasks) != 1 || resp.NextPageToken != "1" || resp.TotalCount != 3 {
		t.Errorf("paged response = %d tasks, token %q, total %d", len(resp.Tasks), resp.NextPageToken, resp.TotalCount)
	}

	w = doRequest(r, http.MethodGet, "/api/v1/tasks?page_size=101", "")
	if w.Code != http.StatusBadRequest {
		t.Errorf("page_size=101 status = %d, want 400", w.Code)
	}
}
