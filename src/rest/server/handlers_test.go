package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

func newTestEngine(t *testing.T) (*gin.Engine, *services.TaskService) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	ts := services.NewTaskService()
	engine := gin.New()
	NewHandler(ts).RegisterRoutes(engine)
	return engine, ts
}

func do(engine *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var resp models.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode error body %q: %v", w.Body.String(), err)
	}
	return resp.Error.Code
}

func makeTask(t *testing.T, ts *services.TaskService, title string, status models.TaskStatus) *models.Task {
	t.Helper()
	task, err := ts.CreateTask(models.CreateTaskRequest{Title: title, Tags: []string{"arch"}})
	if err != nil {
		t.Fatal(err)
	}
	if status != models.TaskStatusPending {
		if _, err := ts.UpdateTaskStatus(task.ID, status); err != nil {
			t.Fatal(err)
		}
	}
	return task
}

func TestArchiveTask(t *testing.T) {
	tests := []struct {
		name     string
		status   models.TaskStatus
		wantCode int
		wantErr  string
	}{
		{"completed", models.TaskStatusCompleted, http.StatusOK, ""},
		{"cancelled", models.TaskStatusCancelled, http.StatusOK, ""},
		{"pending", models.TaskStatusPending, http.StatusConflict, "CONFLICT"},
		{"in_progress", models.TaskStatusInProgress, http.StatusConflict, "CONFLICT"},
		{"on_hold", models.TaskStatusOnHold, http.StatusConflict, "CONFLICT"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine, ts := newTestEngine(t)
			task := makeTask(t, ts, "t", tc.status)
			w := do(engine, http.MethodPost, "/api/v1/tasks/"+task.ID+"/archive", "")
			if w.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (%s)", w.Code, tc.wantCode, w.Body.String())
			}
			if tc.wantErr != "" {
				if got := errorCode(t, w); got != tc.wantErr {
					t.Fatalf("code = %q, want %q", got, tc.wantErr)
				}
				return
			}
			var got models.Task
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !got.Archived || got.ArchivedAt == nil {
				t.Fatalf("task not marked archived: %+v", got)
			}
			if got.Status != tc.status {
				t.Fatalf("status changed to %s", got.Status)
			}
			if got.ArchivedAt.Location().String() != "UTC" {
				t.Fatalf("archived_at not UTC: %v", got.ArchivedAt.Location())
			}
		})
	}
}

func TestArchiveTaskNotFound(t *testing.T) {
	engine, _ := newTestEngine(t)
	w := do(engine, http.MethodPost, "/api/v1/tasks/nope/archive", "")
	if w.Code != http.StatusNotFound || errorCode(t, w) != "NOT_FOUND" {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestArchiveTaskIdempotent(t *testing.T) {
	engine, ts := newTestEngine(t)
	task := makeTask(t, ts, "t", models.TaskStatusCompleted)
	path := "/api/v1/tasks/" + task.ID + "/archive"

	var first, second models.Task
	w := do(engine, http.MethodPost, path, "")
	if w.Code != http.StatusOK {
		t.Fatalf("first archive = %d", w.Code)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &first)
	w = do(engine, http.MethodPost, path, "")
	if w.Code != http.StatusOK {
		t.Fatalf("second archive = %d", w.Code)
	}
	_ = json.Unmarshal(w.Body.Bytes(), &second)
	if first.ArchivedAt == nil || second.ArchivedAt == nil || !first.ArchivedAt.Equal(*second.ArchivedAt) {
		t.Fatalf("archived_at changed: %v -> %v", first.ArchivedAt, second.ArchivedAt)
	}
}

func TestListTasksArchivedVisibility(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantTotal int
		wantLen   int
	}{
		{"default hides archived", "", 2, 2},
		{"include_archived=false", "?include_archived=false", 2, 2},
		{"include_archived=true", "?include_archived=true", 3, 3},
		{"totals computed before pagination", "?page_size=1", 2, 1},
		{"include with pagination", "?include_archived=true&page_size=2", 3, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine, ts := newTestEngine(t) // 2 sample tasks
			task := makeTask(t, ts, "done", models.TaskStatusCompleted)
			if _, err := ts.ArchiveTask(task.ID); err != nil {
				t.Fatal(err)
			}
			w := do(engine, http.MethodGet, "/api/v1/tasks"+tc.query, "")
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", w.Code, w.Body.String())
			}
			var resp models.ListTasksResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			if resp.TotalCount != tc.wantTotal || len(resp.Tasks) != tc.wantLen {
				t.Fatalf("total=%d len=%d, want total=%d len=%d", resp.TotalCount, len(resp.Tasks), tc.wantTotal, tc.wantLen)
			}
		})
	}
}

func TestSearchTasksArchivedVisibility(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantTotal int
	}{
		{"default hides archived", "?q=zebra", 0},
		{"include_archived=true", "?q=zebra&include_archived=true", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine, ts := newTestEngine(t)
			task := makeTask(t, ts, "zebra task", models.TaskStatusCancelled)
			if _, err := ts.ArchiveTask(task.ID); err != nil {
				t.Fatal(err)
			}
			w := do(engine, http.MethodGet, "/api/v1/tasks/search"+tc.query, "")
			var resp models.SearchTasksResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusOK || resp.TotalCount != tc.wantTotal || len(resp.Tasks) != tc.wantTotal {
				t.Fatalf("got %d %+v", w.Code, resp)
			}
		})
	}
}

func TestGetArchivedTaskAndStats(t *testing.T) {
	engine, ts := newTestEngine(t)
	task := makeTask(t, ts, "done", models.TaskStatusCompleted)
	if _, err := ts.ArchiveTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if w := do(engine, http.MethodGet, "/api/v1/tasks/"+task.ID, ""); w.Code != http.StatusOK {
		t.Fatalf("get archived = %d", w.Code)
	}
	w := do(engine, http.MethodGet, "/api/v1/tasks/stats", "")
	var stats models.TaskStats
	_ = json.Unmarshal(w.Body.Bytes(), &stats)
	if stats.Total != 3 {
		t.Fatalf("stats total = %d, want 3", stats.Total)
	}
}

func TestUpdateEndpointsErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"update unknown", http.MethodPut, "/api/v1/tasks/nope", `{"title":"x"}`, http.StatusNotFound, "NOT_FOUND"},
		{"update invalid priority", http.MethodPut, "/api/v1/tasks/ID", `{"priority":"bogus"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"update invalid status", http.MethodPut, "/api/v1/tasks/ID", `{"status":"bogus"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"patch unknown", http.MethodPatch, "/api/v1/tasks/nope/status", `{"status":"completed"}`, http.StatusNotFound, "NOT_FOUND"},
		{"patch invalid", http.MethodPatch, "/api/v1/tasks/ID/status", `{"status":"bogus"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"get unknown", http.MethodGet, "/api/v1/tasks/nope", "", http.StatusNotFound, "NOT_FOUND"},
		{"delete unknown", http.MethodDelete, "/api/v1/tasks/nope", "", http.StatusNotFound, "NOT_FOUND"},
		{"comments unknown task", http.MethodGet, "/api/v1/tasks/nope/comments", "", http.StatusNotFound, "NOT_FOUND"},
		{"add comment unknown task", http.MethodPost, "/api/v1/tasks/nope/comments", `{"author":"a","body":"hi"}`, http.StatusNotFound, "NOT_FOUND"},
		{"delete unknown comment", http.MethodDelete, "/api/v1/tasks/ID/comments/nope", "", http.StatusNotFound, "NOT_FOUND"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			engine, ts := newTestEngine(t)
			task := makeTask(t, ts, "t", models.TaskStatusPending)
			w := do(engine, tc.method, strings.ReplaceAll(tc.path, "ID", task.ID), tc.body)
			if w.Code != tc.wantStatus || errorCode(t, w) != tc.wantCode {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestSearchBindingErrorMessage(t *testing.T) {
	const missingQ = "Query parameter 'q' is required"
	engine, _ := newTestEngine(t)

	w := do(engine, http.MethodGet, "/api/v1/tasks/search?q=go&include_archived=yes", "")
	if w.Code != http.StatusBadRequest || errorCode(t, w) != "VALIDATION_ERROR" || strings.Contains(w.Body.String(), missingQ) {
		t.Fatalf("invalid include_archived: got %d %s", w.Code, w.Body.String())
	}

	w = do(engine, http.MethodGet, "/api/v1/tasks/search", "")
	var resp models.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusBadRequest || resp.Error.Message != missingQ {
		t.Fatalf("missing q: got %d %s", w.Code, w.Body.String())
	}

	if w = do(engine, http.MethodGet, "/api/v1/tasks/search?q=go&include_archived=true", ""); w.Code != http.StatusOK {
		t.Fatalf("include_archived=true: got %d %s", w.Code, w.Body.String())
	}
}
