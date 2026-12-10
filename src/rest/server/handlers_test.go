package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

// newTestRouter builds a fresh service, handler and router for a single test
// so tests never share state.
func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	svc := services.NewTaskService()
	h := NewHandler(svc)
	router := gin.New()
	h.RegisterRoutes(router)
	return router
}

// doRequest performs a request against the router and returns the recorder.
// A nil body sends no request body.
func doRequest(t *testing.T, router *gin.Engine, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()

	var reader *bytes.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}

	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// decodeTask decodes a task from a recorder body.
func decodeTask(t *testing.T, rec *httptest.ResponseRecorder) models.Task {
	t.Helper()
	var task models.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &task); err != nil {
		t.Fatalf("decode task: %v (body=%s)", err, rec.Body.String())
	}
	return task
}

// errorCode extracts error.code from a response body, or "" if absent.
func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var resp models.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode error response: %v (body=%s)", err, rec.Body.String())
	}
	return resp.Error.Code
}

// createTask creates a task through POST /api/v1/tasks and returns it.
func createTask(t *testing.T, router *gin.Engine, title string) models.Task {
	t.Helper()
	rec := doRequest(t, router, http.MethodPost, "/api/v1/tasks", map[string]interface{}{
		"title": title,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create task: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return decodeTask(t, rec)
}

// setStatus changes a task's status through PATCH /api/v1/tasks/:id/status.
func setStatus(t *testing.T, router *gin.Engine, id string, status models.TaskStatus) {
	t.Helper()
	rec := doRequest(t, router, http.MethodPatch, "/api/v1/tasks/"+id+"/status", map[string]interface{}{
		"status": string(status),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("set status %q: status = %d, body = %s", status, rec.Code, rec.Body.String())
	}
}

// createTaskWithStatus creates a task and moves it to the given status.
func createTaskWithStatus(t *testing.T, router *gin.Engine, title string, status models.TaskStatus) models.Task {
	t.Helper()
	task := createTask(t, router, title)
	if status != models.TaskStatusPending {
		setStatus(t, router, task.ID, status)
	}
	return task
}

// listIDs returns the set of task IDs returned by a list or search request.
func listIDs(t *testing.T, router *gin.Engine, path string) map[string]bool {
	t.Helper()
	rec := doRequest(t, router, http.MethodGet, path, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, body = %s", path, rec.Code, rec.Body.String())
	}
	var resp struct {
		Tasks []models.Task `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	ids := make(map[string]bool, len(resp.Tasks))
	for _, task := range resp.Tasks {
		ids[task.ID] = true
	}
	return ids
}

// TestArchiveTask covers the status-based outcomes of the archive endpoint.
func TestArchiveTask(t *testing.T) {
	tests := []struct {
		name         string
		status       models.TaskStatus
		wantStatus   int
		wantCode     string
		wantArchived bool
	}{
		{"completed", models.TaskStatusCompleted, http.StatusOK, "", true},
		{"cancelled", models.TaskStatusCancelled, http.StatusOK, "", true},
		{"pending", models.TaskStatusPending, http.StatusConflict, "CONFLICT", false},
		{"in_progress", models.TaskStatusInProgress, http.StatusConflict, "CONFLICT", false},
		{"on_hold", models.TaskStatusOnHold, http.StatusConflict, "CONFLICT", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := newTestRouter(t)
			task := createTaskWithStatus(t, router, "archive "+tt.name, tt.status)

			rec := doRequest(t, router, http.MethodPost, "/api/v1/tasks/"+task.ID+"/archive", nil)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tt.wantStatus, rec.Body.String())
			}

			if tt.wantCode != "" {
				if got := errorCode(t, rec); got != tt.wantCode {
					t.Errorf("error code = %q, want %q", got, tt.wantCode)
				}
				// The task must remain unarchived.
				got := decodeTask(t, doRequest(t, router, http.MethodGet, "/api/v1/tasks/"+task.ID, nil))
				if got.Archived || got.ArchivedAt != nil {
					t.Errorf("task was archived despite conflict: %+v", got)
				}
				return
			}

			got := decodeTask(t, rec)
			if got.ID != task.ID {
				t.Errorf("id = %q, want %q", got.ID, task.ID)
			}
			if got.Archived != tt.wantArchived {
				t.Errorf("archived = %v, want %v", got.Archived, tt.wantArchived)
			}
			if got.ArchivedAt == nil {
				t.Fatal("archived_at is not set")
			}
			if got.Status != tt.status {
				t.Errorf("status = %q, want %q", got.Status, tt.status)
			}
		})
	}
}

// TestArchiveTaskNotFound verifies the 404 response for an unknown id.
func TestArchiveTaskNotFound(t *testing.T) {
	router := newTestRouter(t)

	rec := doRequest(t, router, http.MethodPost, "/api/v1/tasks/does-not-exist/archive", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if got := errorCode(t, rec); got != "NOT_FOUND" {
		t.Errorf("error code = %q, want NOT_FOUND", got)
	}
}

// TestArchiveTaskIdempotent verifies repeat archives succeed and keep the
// original archived_at timestamp.
func TestArchiveTaskIdempotent(t *testing.T) {
	router := newTestRouter(t)
	task := createTaskWithStatus(t, router, "idempotent", models.TaskStatusCompleted)
	path := "/api/v1/tasks/" + task.ID + "/archive"

	first := doRequest(t, router, http.MethodPost, path, nil)
	if first.Code != http.StatusOK {
		t.Fatalf("first archive status = %d, body = %s", first.Code, first.Body.String())
	}
	firstTask := decodeTask(t, first)
	if firstTask.ArchivedAt == nil {
		t.Fatal("first archive: archived_at is not set")
	}

	time.Sleep(5 * time.Millisecond)

	second := doRequest(t, router, http.MethodPost, path, nil)
	if second.Code != http.StatusOK {
		t.Fatalf("second archive status = %d, body = %s", second.Code, second.Body.String())
	}
	secondTask := decodeTask(t, second)
	if !secondTask.Archived {
		t.Error("second archive: archived = false")
	}
	if secondTask.ArchivedAt == nil || !secondTask.ArchivedAt.Equal(*firstTask.ArchivedAt) {
		t.Errorf("archived_at changed: first=%v second=%v", firstTask.ArchivedAt, secondTask.ArchivedAt)
	}
}

// TestArchivedVisibility verifies archived tasks are hidden by default and
// shown with include_archived=true on both list and search.
func TestArchivedVisibility(t *testing.T) {
	const marker = "zq9visibility"

	tests := []struct {
		name string
		path func(extra string) string
	}{
		{
			name: "list",
			path: func(extra string) string { return "/api/v1/tasks?page_size=100" + extra },
		},
		{
			name: "search",
			path: func(extra string) string { return "/api/v1/tasks/search?q=" + marker + extra },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := newTestRouter(t)
			archived := createTaskWithStatus(t, router, marker+" archived", models.TaskStatusCompleted)
			active := createTaskWithStatus(t, router, marker+" active", models.TaskStatusPending)

			rec := doRequest(t, router, http.MethodPost, "/api/v1/tasks/"+archived.ID+"/archive", nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("archive status = %d, body = %s", rec.Code, rec.Body.String())
			}

			// Default: archived task hidden, active task visible.
			ids := listIDs(t, router, tt.path(""))
			if ids[archived.ID] {
				t.Error("archived task visible by default")
			}
			if !ids[active.ID] {
				t.Error("active task missing by default")
			}

			// Explicit false behaves like the default.
			ids = listIDs(t, router, tt.path("&include_archived=false"))
			if ids[archived.ID] {
				t.Error("archived task visible with include_archived=false")
			}

			// include_archived=true shows both.
			ids = listIDs(t, router, tt.path("&include_archived=true"))
			if !ids[archived.ID] {
				t.Error("archived task missing with include_archived=true")
			}
			if !ids[active.ID] {
				t.Error("active task missing with include_archived=true")
			}
		})
	}
}

// TestInvalidIncludeArchived verifies a non-boolean include_archived is a
// validation error on both list and search.
func TestInvalidIncludeArchived(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"list", "/api/v1/tasks?" + url.Values{"include_archived": {"notabool"}}.Encode()},
		{"search", "/api/v1/tasks/search?" + url.Values{"q": {"task"}, "include_archived": {"notabool"}}.Encode()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := newTestRouter(t)
			rec := doRequest(t, router, http.MethodGet, tt.path, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if got := errorCode(t, rec); got != "VALIDATION_ERROR" {
				t.Errorf("error code = %q, want VALIDATION_ERROR", got)
			}
		})
	}
}

// TestSearchInvalidIncludeArchivedMessage verifies the search error message
// does not claim q is missing when q is present.
func TestSearchInvalidIncludeArchivedMessage(t *testing.T) {
	router := newTestRouter(t)
	rec := doRequest(t, router, http.MethodGet, "/api/v1/tasks/search?q=task&include_archived=notabool", nil)
	var resp models.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Error.Message == "Query parameter 'q' is required" {
		t.Errorf("misleading message: %q", resp.Error.Message)
	}
}

// TestGetArchivedTask verifies GET /:id still returns an archived task.
func TestGetArchivedTask(t *testing.T) {
	router := newTestRouter(t)
	task := createTaskWithStatus(t, router, "get archived", models.TaskStatusCancelled)

	if rec := doRequest(t, router, http.MethodPost, "/api/v1/tasks/"+task.ID+"/archive", nil); rec.Code != http.StatusOK {
		t.Fatalf("archive status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec := doRequest(t, router, http.MethodGet, "/api/v1/tasks/"+task.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := decodeTask(t, rec)
	if got.ID != task.ID || !got.Archived || got.ArchivedAt == nil {
		t.Errorf("unexpected task: %+v", got)
	}
}

// TestStatsUnchangedByArchiving verifies archiving does not alter stats.
func TestStatsUnchangedByArchiving(t *testing.T) {
	router := newTestRouter(t)
	task := createTaskWithStatus(t, router, "stats", models.TaskStatusCompleted)

	getStats := func() models.TaskStats {
		rec := doRequest(t, router, http.MethodGet, "/api/v1/tasks/stats", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("stats status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var stats models.TaskStats
		if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
			t.Fatalf("decode stats: %v", err)
		}
		return stats
	}

	before := getStats()

	if rec := doRequest(t, router, http.MethodPost, "/api/v1/tasks/"+task.ID+"/archive", nil); rec.Code != http.StatusOK {
		t.Fatalf("archive status = %d, body = %s", rec.Code, rec.Body.String())
	}

	after := getStats()

	if before.Total != after.Total {
		t.Errorf("total changed: %d -> %d", before.Total, after.Total)
	}
	for status, n := range before.ByStatus {
		if after.ByStatus[status] != n {
			t.Errorf("by_status[%s] changed: %d -> %d", status, n, after.ByStatus[status])
		}
	}
	for priority, n := range before.ByPriority {
		if after.ByPriority[priority] != n {
			t.Errorf("by_priority[%s] changed: %d -> %d", priority, n, after.ByPriority[priority])
		}
	}
}
