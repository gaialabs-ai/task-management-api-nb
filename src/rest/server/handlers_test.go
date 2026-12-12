package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	logger := logging.New("error", "json", io.Discard)
	return newRouterWithAudit(logger)
}

func do(t *testing.T, r http.Handler, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, reader)
	if reader != nil {
		req.Header.Set("Content-Type", "application/json")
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

func expectStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, want, w.Body.String())
	}
}

func expectError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	expectStatus(t, w, status)
	var resp models.ErrorResponse
	decode(t, w, &resp)
	if resp.Error.Code != code {
		t.Fatalf("error code = %q, want %q; body: %s", resp.Error.Code, code, w.Body.String())
	}
	if resp.Error.Message == "" {
		t.Errorf("error message should not be empty")
	}
}

func createTask(t *testing.T, r http.Handler, body map[string]interface{}) models.Task {
	t.Helper()
	w := do(t, r, http.MethodPost, "/api/v1/tasks", body)
	expectStatus(t, w, http.StatusCreated)
	var task models.Task
	decode(t, w, &task)
	return task
}

func listTasks(t *testing.T, r http.Handler, query string) models.ListTasksResponse {
	t.Helper()
	w := do(t, r, http.MethodGet, "/api/v1/tasks"+query, nil)
	expectStatus(t, w, http.StatusOK)
	var resp models.ListTasksResponse
	decode(t, w, &resp)
	return resp
}

func TestHealth(t *testing.T) {
	r := newTestRouter(t)
	w := do(t, r, http.MethodGet, "/health", nil)
	expectStatus(t, w, http.StatusOK)

	var body map[string]interface{}
	decode(t, w, &body)
	if body["status"] != "healthy" {
		t.Errorf("status = %v, want healthy", body["status"])
	}
	if body["service"] == nil || body["version"] == nil || body["timestamp"] == nil || body["process"] == nil {
		t.Errorf("health response missing fields: %v", body)
	}
}

func TestListTasksDefaults(t *testing.T) {
	r := newTestRouter(t)
	resp := listTasks(t, r, "")
	if resp.TotalCount != len(resp.Tasks) || resp.TotalCount < 1 {
		t.Errorf("expected all tasks on default page, total=%d len=%d", resp.TotalCount, len(resp.Tasks))
	}
	if resp.NextPageToken != "" {
		t.Errorf("unexpected next_page_token %q", resp.NextPageToken)
	}
}

func TestListTasksPageSizeValidation(t *testing.T) {
	r := newTestRouter(t)
	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"zero", "?page_size=0", http.StatusBadRequest},
		{"too large", "?page_size=101", http.StatusBadRequest},
		{"negative", "?page_size=-1", http.StatusBadRequest},
		{"non numeric", "?page_size=abc", http.StatusBadRequest},
		{"min", "?page_size=1", http.StatusOK},
		{"max", "?page_size=100", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, r, http.MethodGet, "/api/v1/tasks"+tt.query, nil)
			if tt.want == http.StatusBadRequest {
				expectError(t, w, tt.want, "VALIDATION_ERROR")
			} else {
				expectStatus(t, w, tt.want)
			}
		})
	}
}

func TestListTasksPagination(t *testing.T) {
	r := newTestRouter(t)
	for i := 0; i < 3; i++ {
		createTask(t, r, map[string]interface{}{"title": fmt.Sprintf("page-%d", i)})
	}
	total := listTasks(t, r, "").TotalCount

	seen := map[string]bool{}
	token := ""
	pages := 0
	for {
		q := "?page_size=2"
		if token != "" {
			q += "&page_token=" + token
		}
		resp := listTasks(t, r, q)
		if resp.TotalCount != total {
			t.Fatalf("total_count = %d, want %d", resp.TotalCount, total)
		}
		if len(resp.Tasks) > 2 {
			t.Fatalf("page larger than page_size: %d", len(resp.Tasks))
		}
		for _, task := range resp.Tasks {
			if seen[task.ID] {
				t.Fatalf("task %s repeated across pages", task.ID)
			}
			seen[task.ID] = true
		}
		pages++
		if resp.NextPageToken == "" {
			break
		}
		// page_token is opaque: it must not be a bare integer offset.
		if _, err := strconv.Atoi(resp.NextPageToken); err == nil {
			t.Fatalf("next_page_token = %q must be opaque", resp.NextPageToken)
		}
		token = resp.NextPageToken
		if pages > total {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(seen) != total {
		t.Errorf("paged through %d tasks, want %d", len(seen), total)
	}
}

func TestListTasksFilters(t *testing.T) {
	r := newTestRouter(t)
	a := createTask(t, r, map[string]interface{}{"title": "fa", "tags": []string{"ft1", "ft2"}, "assigned_to": "zoe"})
	createTask(t, r, map[string]interface{}{"title": "fb", "tags": []string{"ft1"}, "assigned_to": "yan"})
	if w := do(t, r, http.MethodPatch, "/api/v1/tasks/"+a.ID+"/status", map[string]string{"status": "completed"}); w.Code != http.StatusOK {
		t.Fatalf("patch status: %d %s", w.Code, w.Body.String())
	}

	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"status", "?status=completed", 1},
		{"assigned_to", "?assigned_to=yan", 1},
		{"single tag", "?tags=ft1", 2},
		{"multiple tags require all", "?tags=ft1,ft2", 1},
		{"combined", "?tags=ft1&assigned_to=zoe&status=completed", 1},
		{"no match", "?assigned_to=nobody", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := listTasks(t, r, tt.query)
			if resp.TotalCount != tt.want || len(resp.Tasks) != tt.want {
				t.Errorf("total=%d len=%d, want %d", resp.TotalCount, len(resp.Tasks), tt.want)
			}
		})
	}
}

func TestListTasksSortOrders(t *testing.T) {
	r := newTestRouter(t)
	now := time.Now().UTC()
	for i, p := range []string{"low", "critical", "medium", "high"} {
		createTask(t, r, map[string]interface{}{
			"title":    fmt.Sprintf("s-%s", p),
			"priority": p,
			"tags":     []string{"sorttag"},
			"due_date": now.Add(time.Duration(4-i) * time.Hour).Format(time.RFC3339),
		})
	}

	t.Run("priority_desc", func(t *testing.T) {
		resp := listTasks(t, r, "?tags=sorttag&sort_order=priority_desc")
		for i := 1; i < len(resp.Tasks); i++ {
			if resp.Tasks[i-1].Priority.GetValue() < resp.Tasks[i].Priority.GetValue() {
				t.Errorf("not sorted by priority desc: %v", resp.Tasks)
			}
		}
		if resp.Tasks[0].Priority != models.TaskPriorityCritical {
			t.Errorf("first priority = %s", resp.Tasks[0].Priority)
		}
	})
	t.Run("priority_asc", func(t *testing.T) {
		resp := listTasks(t, r, "?tags=sorttag&sort_order=priority_asc")
		for i := 1; i < len(resp.Tasks); i++ {
			if resp.Tasks[i-1].Priority.GetValue() > resp.Tasks[i].Priority.GetValue() {
				t.Errorf("not sorted by priority asc: %v", resp.Tasks)
			}
		}
		if resp.Tasks[0].Priority != models.TaskPriorityLow {
			t.Errorf("first priority = %s", resp.Tasks[0].Priority)
		}
	})
	t.Run("due_date_asc", func(t *testing.T) {
		resp := listTasks(t, r, "?tags=sorttag&sort_order=due_date_asc")
		for i := 1; i < len(resp.Tasks); i++ {
			if resp.Tasks[i-1].DueDate.After(*resp.Tasks[i].DueDate) {
				t.Errorf("not sorted by due date asc")
			}
		}
	})
	t.Run("due_date_desc", func(t *testing.T) {
		resp := listTasks(t, r, "?tags=sorttag&sort_order=due_date_desc")
		for i := 1; i < len(resp.Tasks); i++ {
			if resp.Tasks[i-1].DueDate.Before(*resp.Tasks[i].DueDate) {
				t.Errorf("not sorted by due date desc")
			}
		}
	})
	t.Run("created_at_asc", func(t *testing.T) {
		resp := listTasks(t, r, "?sort_order=created_at_asc")
		for i := 1; i < len(resp.Tasks); i++ {
			if resp.Tasks[i-1].CreatedAt.After(resp.Tasks[i].CreatedAt) {
				t.Errorf("not sorted by created_at asc")
			}
		}
	})
	t.Run("created_at_desc", func(t *testing.T) {
		resp := listTasks(t, r, "?sort_order=created_at_desc")
		for i := 1; i < len(resp.Tasks); i++ {
			if resp.Tasks[i-1].CreatedAt.Before(resp.Tasks[i].CreatedAt) {
				t.Errorf("not sorted by created_at desc")
			}
		}
	})
}

func TestSearchTasks(t *testing.T) {
	r := newTestRouter(t)
	createTask(t, r, map[string]interface{}{"title": "Zebra crossing", "description": "stripes"})
	createTask(t, r, map[string]interface{}{"title": "Other", "description": "a ZEBRA appears"})
	createTask(t, r, map[string]interface{}{"title": "Third", "tags": []string{"zebra"}})

	t.Run("matches title description and tags", func(t *testing.T) {
		w := do(t, r, http.MethodGet, "/api/v1/tasks/search?q=zebra", nil)
		expectStatus(t, w, http.StatusOK)
		var resp models.SearchTasksResponse
		decode(t, w, &resp)
		if resp.TotalCount != 3 || len(resp.Tasks) != 3 || resp.Query != "zebra" {
			t.Errorf("unexpected response: %+v", resp)
		}
		if resp.Tasks[0].Title != "Zebra crossing" {
			t.Errorf("title match should rank first, got %q", resp.Tasks[0].Title)
		}
	})
	t.Run("page_size limits results", func(t *testing.T) {
		w := do(t, r, http.MethodGet, "/api/v1/tasks/search?q=zebra&page_size=1", nil)
		expectStatus(t, w, http.StatusOK)
		var resp models.SearchTasksResponse
		decode(t, w, &resp)
		if resp.TotalCount != 3 || len(resp.Tasks) != 1 {
			t.Errorf("unexpected response: %+v", resp)
		}
	})
	t.Run("no match returns empty list", func(t *testing.T) {
		w := do(t, r, http.MethodGet, "/api/v1/tasks/search?q=qqqqqq", nil)
		expectStatus(t, w, http.StatusOK)
		var resp models.SearchTasksResponse
		decode(t, w, &resp)
		if resp.TotalCount != 0 || resp.Tasks == nil || len(resp.Tasks) != 0 {
			t.Errorf("unexpected response: %+v", resp)
		}
	})
	t.Run("missing q is 400", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/search", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("empty q is 400", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/search?q=", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	})
}

func TestTaskStats(t *testing.T) {
	r := newTestRouter(t)

	get := func() models.TaskStats {
		w := do(t, r, http.MethodGet, "/api/v1/tasks/stats", nil)
		expectStatus(t, w, http.StatusOK)
		var stats models.TaskStats
		decode(t, w, &stats)
		return stats
	}

	before := get()
	if len(before.ByStatus) != 5 || len(before.ByPriority) != 4 {
		t.Errorf("stats should include all keys: %+v", before)
	}

	task := createTask(t, r, map[string]interface{}{"title": "stat", "priority": "critical"})
	do(t, r, http.MethodPatch, "/api/v1/tasks/"+task.ID+"/status", map[string]string{"status": "on_hold"})

	after := get()
	if after.Total != before.Total+1 ||
		after.ByStatus[models.TaskStatusOnHold] != before.ByStatus[models.TaskStatusOnHold]+1 ||
		after.ByPriority[models.TaskPriorityCritical] != before.ByPriority[models.TaskPriorityCritical]+1 {
		t.Errorf("stats did not reflect change: before=%+v after=%+v", before, after)
	}
}

func TestGetTask(t *testing.T) {
	r := newTestRouter(t)
	created := createTask(t, r, map[string]interface{}{"title": "get me"})

	w := do(t, r, http.MethodGet, "/api/v1/tasks/"+created.ID, nil)
	expectStatus(t, w, http.StatusOK)
	var got models.Task
	decode(t, w, &got)
	if got.ID != created.ID || got.Title != "get me" {
		t.Errorf("unexpected task %+v", got)
	}

	expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/does-not-exist", nil), http.StatusNotFound, "NOT_FOUND")
}

func TestCreateTask(t *testing.T) {
	r := newTestRouter(t)

	t.Run("success", func(t *testing.T) {
		w := do(t, r, http.MethodPost, "/api/v1/tasks", map[string]interface{}{
			"title":       "new task",
			"description": "desc",
			"priority":    "high",
			"tags":        []string{"x", "y"},
			"assigned_to": "alice",
		})
		expectStatus(t, w, http.StatusCreated)
		var task models.Task
		decode(t, w, &task)
		if task.ID == "" || task.Title != "new task" || task.Priority != models.TaskPriorityHigh ||
			task.Status != models.TaskStatusPending || len(task.Tags) != 2 ||
			task.AssignedTo == nil || *task.AssignedTo != "alice" {
			t.Errorf("unexpected task %+v", task)
		}
		if loc := w.Header().Get("Location"); loc != "/api/v1/tasks/"+task.ID {
			t.Errorf("Location = %q", loc)
		}
	})
	t.Run("defaults", func(t *testing.T) {
		task := createTask(t, r, map[string]interface{}{"title": "minimal"})
		if task.Priority != models.TaskPriorityMedium || task.Status != models.TaskStatusPending || task.Tags == nil {
			t.Errorf("unexpected defaults %+v", task)
		}
	})
	t.Run("missing title", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPost, "/api/v1/tasks", map[string]interface{}{"description": "x"}), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("title too long", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPost, "/api/v1/tasks", map[string]interface{}{"title": strings.Repeat("a", 201)}), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("malformed json", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPost, "/api/v1/tasks", "{not json"), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("invalid priority", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPost, "/api/v1/tasks", map[string]interface{}{"title": "t", "priority": "urgent"}), http.StatusBadRequest, "VALIDATION_ERROR")
	})
}

func TestUpdateTask(t *testing.T) {
	r := newTestRouter(t)
	created := createTask(t, r, map[string]interface{}{"title": "orig", "description": "keep"})

	t.Run("success", func(t *testing.T) {
		w := do(t, r, http.MethodPut, "/api/v1/tasks/"+created.ID, map[string]interface{}{
			"title":    "updated",
			"priority": "critical",
			"status":   "in_progress",
		})
		expectStatus(t, w, http.StatusOK)
		var task models.Task
		decode(t, w, &task)
		if task.Title != "updated" || task.Priority != models.TaskPriorityCritical ||
			task.Status != models.TaskStatusInProgress || task.Description != "keep" {
			t.Errorf("unexpected task %+v", task)
		}
	})
	t.Run("completed sets completed_at", func(t *testing.T) {
		w := do(t, r, http.MethodPut, "/api/v1/tasks/"+created.ID, map[string]interface{}{"status": "completed"})
		expectStatus(t, w, http.StatusOK)
		var task models.Task
		decode(t, w, &task)
		if task.CompletedAt == nil {
			t.Errorf("completed_at should be set")
		}
	})
	t.Run("not found", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPut, "/api/v1/tasks/nope", map[string]interface{}{"title": "x"}), http.StatusNotFound, "NOT_FOUND")
	})
	t.Run("invalid status", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPut, "/api/v1/tasks/"+created.ID, map[string]interface{}{"status": "bogus"}), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("invalid priority", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPut, "/api/v1/tasks/"+created.ID, map[string]interface{}{"priority": "bogus"}), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("malformed json", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPut, "/api/v1/tasks/"+created.ID, "{bad"), http.StatusBadRequest, "VALIDATION_ERROR")
	})
}

func TestUpdateTaskStatus(t *testing.T) {
	r := newTestRouter(t)
	created := createTask(t, r, map[string]interface{}{"title": "status"})

	t.Run("success", func(t *testing.T) {
		w := do(t, r, http.MethodPatch, "/api/v1/tasks/"+created.ID+"/status", map[string]string{"status": "in_progress"})
		expectStatus(t, w, http.StatusOK)
		var task models.Task
		decode(t, w, &task)
		if task.Status != models.TaskStatusInProgress {
			t.Errorf("status = %s", task.Status)
		}
	})
	t.Run("invalid status", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPatch, "/api/v1/tasks/"+created.ID+"/status", map[string]string{"status": "bogus"}), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("missing status", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPatch, "/api/v1/tasks/"+created.ID+"/status", map[string]string{}), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("not found", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPatch, "/api/v1/tasks/nope/status", map[string]string{"status": "completed"}), http.StatusNotFound, "NOT_FOUND")
	})
}

func TestDeleteTask(t *testing.T) {
	r := newTestRouter(t)
	created := createTask(t, r, map[string]interface{}{"title": "delete me"})

	w := do(t, r, http.MethodDelete, "/api/v1/tasks/"+created.ID, nil)
	expectStatus(t, w, http.StatusNoContent)
	if w.Body.Len() != 0 {
		t.Errorf("expected empty body, got %q", w.Body.String())
	}

	expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/"+created.ID, nil), http.StatusNotFound, "NOT_FOUND")
	expectError(t, do(t, r, http.MethodDelete, "/api/v1/tasks/"+created.ID, nil), http.StatusNotFound, "NOT_FOUND")
}

func TestComments(t *testing.T) {
	r := newTestRouter(t)
	task := createTask(t, r, map[string]interface{}{"title": "commented"})
	base := "/api/v1/tasks/" + task.ID + "/comments"

	t.Run("list empty", func(t *testing.T) {
		w := do(t, r, http.MethodGet, base, nil)
		expectStatus(t, w, http.StatusOK)
		var resp models.ListCommentsResponse
		decode(t, w, &resp)
		if resp.Total != 0 || resp.Comments == nil || len(resp.Comments) != 0 {
			t.Errorf("unexpected response %+v", resp)
		}
	})

	var comment models.Comment
	t.Run("add", func(t *testing.T) {
		w := do(t, r, http.MethodPost, base, map[string]string{"author": "alice", "body": "hello"})
		expectStatus(t, w, http.StatusCreated)
		decode(t, w, &comment)
		if comment.ID == "" || comment.TaskID != task.ID || comment.Author != "alice" || comment.Body != "hello" {
			t.Errorf("unexpected comment %+v", comment)
		}
	})
	t.Run("list after add", func(t *testing.T) {
		w := do(t, r, http.MethodGet, base, nil)
		expectStatus(t, w, http.StatusOK)
		var resp models.ListCommentsResponse
		decode(t, w, &resp)
		if resp.Total != 1 || len(resp.Comments) != 1 || resp.Comments[0].ID != comment.ID {
			t.Errorf("unexpected response %+v", resp)
		}
	})
	t.Run("add validation", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodPost, base, map[string]string{"author": "alice"}), http.StatusBadRequest, "VALIDATION_ERROR")
		expectError(t, do(t, r, http.MethodPost, base, map[string]string{"body": "x"}), http.StatusBadRequest, "VALIDATION_ERROR")
	})
	t.Run("task not found", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/nope/comments", nil), http.StatusNotFound, "NOT_FOUND")
		expectError(t, do(t, r, http.MethodPost, "/api/v1/tasks/nope/comments", map[string]string{"author": "a", "body": "b"}), http.StatusNotFound, "NOT_FOUND")
		expectError(t, do(t, r, http.MethodDelete, "/api/v1/tasks/nope/comments/"+comment.ID, nil), http.StatusNotFound, "NOT_FOUND")
	})
	t.Run("delete comment not found", func(t *testing.T) {
		expectError(t, do(t, r, http.MethodDelete, base+"/missing", nil), http.StatusNotFound, "NOT_FOUND")
	})
	t.Run("delete", func(t *testing.T) {
		w := do(t, r, http.MethodDelete, base+"/"+comment.ID, nil)
		expectStatus(t, w, http.StatusNoContent)

		w = do(t, r, http.MethodGet, base, nil)
		var resp models.ListCommentsResponse
		decode(t, w, &resp)
		if resp.Total != 0 {
			t.Errorf("comment should be removed, total=%d", resp.Total)
		}
		expectError(t, do(t, r, http.MethodDelete, base+"/"+comment.ID, nil), http.StatusNotFound, "NOT_FOUND")
	})
}

func TestCORS(t *testing.T) {
	r := newTestRouter(t)

	t.Run("preflight", func(t *testing.T) {
		w := do(t, r, http.MethodOptions, "/api/v1/tasks", nil)
		expectStatus(t, w, http.StatusNoContent)
		if w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("missing allow-origin header")
		}
		if !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "PATCH") {
			t.Errorf("allow-methods = %q", w.Header().Get("Access-Control-Allow-Methods"))
		}
		if w.Header().Get("Access-Control-Allow-Headers") == "" {
			t.Errorf("missing allow-headers")
		}
	})
	t.Run("regular response has CORS header", func(t *testing.T) {
		w := do(t, r, http.MethodGet, "/health", nil)
		if w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("missing allow-origin header")
		}
	})
}

func TestRequestIDHeader(t *testing.T) {
	r := newTestRouter(t)

	t.Run("echoes provided id", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Header.Set("X-Request-ID", "my-request-id")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if got := w.Header().Get("X-Request-ID"); got != "my-request-id" {
			t.Errorf("X-Request-ID = %q", got)
		}
	})
	t.Run("generates id when absent", func(t *testing.T) {
		w := do(t, r, http.MethodGet, "/health", nil)
		a := w.Header().Get("X-Request-ID")
		b := do(t, r, http.MethodGet, "/health", nil).Header().Get("X-Request-ID")
		if a == "" || b == "" || a == b {
			t.Errorf("expected distinct generated ids, got %q and %q", a, b)
		}
	})
}

func TestRequestLoggingIncludesRequestID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	r := newRouterWithAudit(logging.New("debug", "json", &buf))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", strings.NewReader(`{"title":"top secret title"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "log-rid")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	expectStatus(t, w, http.StatusCreated)

	out := buf.String()
	if !strings.Contains(out, `"msg":"task created"`) || !strings.Contains(out, `"msg":"request completed"`) {
		t.Errorf("expected service and request log lines:\n%s", out)
	}
	if !strings.Contains(out, `"request_id":"log-rid"`) {
		t.Errorf("expected request_id in logs:\n%s", out)
	}
	if strings.Contains(out, "top secret title") {
		t.Errorf("request bodies must not be logged:\n%s", out)
	}
}

// newRouterWithAudit wires a router with fresh task and audit services.
func newRouterWithAudit(logger *slog.Logger) *gin.Engine {
	audit := services.NewAuditService()
	return NewRouter(logger, services.NewTaskService(audit), audit)
}
