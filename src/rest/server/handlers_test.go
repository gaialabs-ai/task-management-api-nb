package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apperr"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unknownID is a well-formed UUID that no task has.
const unknownID = "00000000-0000-4000-8000-000000000000"

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewHandler(services.NewTaskService()).RegisterRoutes(router)
	return router
}

func do(t *testing.T, router *gin.Engine, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	switch b := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		raw, err := json.Marshal(b)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v interface{}) {
	t.Helper()
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), v), w.Body.String())
}

func errCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var resp models.ErrorResponse
	decode(t, w, &resp)
	return resp.Error.Code
}

func createTask(t *testing.T, router *gin.Engine, body interface{}) models.Task {
	t.Helper()
	w := do(t, router, http.MethodPost, "/api/v1/tasks", body)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var task models.Task
	decode(t, w, &task)
	return task
}

func TestHealth(t *testing.T) {
	router := newTestRouter(t)
	w := do(t, router, http.MethodGet, "/health", nil)
	assert.Equal(t, http.StatusOK, w.Code)
	var body map[string]interface{}
	decode(t, w, &body)
	assert.Equal(t, "healthy", body["status"])
	assert.Equal(t, "task-api-go", body["service"])
	assert.Contains(t, body, "process")
}

func TestListTasks(t *testing.T) {
	router := newTestRouter(t)
	tests := []struct {
		name      string
		query     string
		wantCode  int
		wantTotal int
		wantCount int
	}{
		{"default returns sample data", "", 200, 2, 2},
		{"page size limits results", "?page_size=1", 200, 2, 1},
		{"filter by status", "?status=pending", 200, 2, 2},
		{"filter by tags", "?tags=grpc", 200, 1, 1},
		{"filter by multiple tags", "?tags=go,rest", 200, 1, 1},
		{"filter no match", "?status=completed", 200, 0, 0},
		{"sort order", "?sort_order=priority_desc", 200, 2, 2},
		{"page token beyond end", "?page_token=50", 200, 2, 0},
		{"page size zero rejected", "?page_size=0", 400, 0, 0},
		{"page size too large rejected", "?page_size=101", 400, 0, 0},
		{"page size not a number rejected", "?page_size=abc", 400, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, router, http.MethodGet, "/api/v1/tasks"+tt.query, nil)
			require.Equal(t, tt.wantCode, w.Code, w.Body.String())
			if tt.wantCode != 200 {
				assert.Equal(t, "VALIDATION_ERROR", errCode(t, w))
				return
			}
			var resp models.ListTasksResponse
			decode(t, w, &resp)
			assert.Equal(t, tt.wantTotal, resp.TotalCount)
			assert.Len(t, resp.Tasks, tt.wantCount)
		})
	}
}

func TestListTasksPagination(t *testing.T) {
	router := newTestRouter(t)
	w := do(t, router, http.MethodGet, "/api/v1/tasks?page_size=1", nil)
	var resp models.ListTasksResponse
	decode(t, w, &resp)
	assert.Equal(t, "1", resp.NextPageToken)
	w = do(t, router, http.MethodGet, "/api/v1/tasks?page_size=1&page_token=1", nil)
	var last models.ListTasksResponse
	decode(t, w, &last)
	assert.Empty(t, last.NextPageToken)
	assert.Len(t, last.Tasks, 1)
}

func TestSearchTasks(t *testing.T) {
	router := newTestRouter(t)
	tests := []struct {
		name      string
		query     string
		wantCode  int
		wantTotal int
	}{
		{"match title", "?q=gRPC", 200, 1},
		{"match tag", "?q=protobuf", 200, 1},
		{"no match", "?q=zzzz", 200, 0},
		{"missing q", "", 400, 0},
		{"empty q", "?q=", 400, 0},
		{"page size too large", "?q=go&page_size=101", 400, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, router, http.MethodGet, "/api/v1/tasks/search"+tt.query, nil)
			require.Equal(t, tt.wantCode, w.Code, w.Body.String())
			if tt.wantCode != 200 {
				assert.Equal(t, "VALIDATION_ERROR", errCode(t, w))
				return
			}
			var resp models.SearchTasksResponse
			decode(t, w, &resp)
			assert.Equal(t, tt.wantTotal, resp.TotalCount)
		})
	}
}

func TestStats(t *testing.T) {
	router := newTestRouter(t)
	w := do(t, router, http.MethodGet, "/api/v1/tasks/stats", nil)
	require.Equal(t, 200, w.Code)
	var stats models.TaskStats
	decode(t, w, &stats)
	assert.Equal(t, 2, stats.Total)
	assert.Equal(t, 2, stats.ByStatus[models.TaskStatusPending])
	assert.Equal(t, 0, stats.ByStatus[models.TaskStatusOnHold])
	assert.Equal(t, 1, stats.ByPriority[models.TaskPriorityHigh])
	assert.Len(t, stats.ByPriority, 4)
}

func TestCreateTask(t *testing.T) {
	router := newTestRouter(t)
	tests := []struct {
		name     string
		body     interface{}
		wantCode int
		wantErr  string
	}{
		{"minimal", map[string]interface{}{"title": "A"}, 201, ""},
		{"full", map[string]interface{}{"title": "A", "priority": "high", "tags": []string{"x"}, "description": "d"}, 201, ""},
		{"missing title", map[string]interface{}{"description": "d"}, 400, "VALIDATION_ERROR"},
		{"empty title", map[string]interface{}{"title": ""}, 400, "VALIDATION_ERROR"},
		{"title too long", map[string]interface{}{"title": string(bytes.Repeat([]byte("a"), 201))}, 400, "VALIDATION_ERROR"},
		{"invalid priority", map[string]interface{}{"title": "A", "priority": "urgent"}, 400, "VALIDATION_ERROR"},
		{"malformed json", "{not json", 400, "VALIDATION_ERROR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, router, http.MethodPost, "/api/v1/tasks", tt.body)
			require.Equal(t, tt.wantCode, w.Code, w.Body.String())
			if tt.wantErr != "" {
				assert.Equal(t, tt.wantErr, errCode(t, w))
				return
			}
			var task models.Task
			decode(t, w, &task)
			assert.Equal(t, "/api/v1/tasks/"+task.ID, w.Header().Get("Location"))
			assert.Equal(t, models.TaskStatusPending, task.Status)
			assert.NotNil(t, task.Tags)
		})
	}
}

func TestCreateTaskDefaults(t *testing.T) {
	router := newTestRouter(t)
	task := createTask(t, router, map[string]interface{}{"title": "A"})
	assert.Equal(t, models.TaskPriorityMedium, task.Priority)
	assert.Equal(t, "system", task.CreatedBy)
	assert.Empty(t, task.Tags)
}

func TestGetTask(t *testing.T) {
	router := newTestRouter(t)
	task := createTask(t, router, map[string]interface{}{"title": "A"})

	w := do(t, router, http.MethodGet, "/api/v1/tasks/"+task.ID, nil)
	require.Equal(t, 200, w.Code)
	var got models.Task
	decode(t, w, &got)
	assert.Equal(t, task.ID, got.ID)

	w = do(t, router, http.MethodGet, "/api/v1/tasks/"+unknownID, nil)
	assert.Equal(t, 404, w.Code)
	assert.Equal(t, "NOT_FOUND", errCode(t, w))
}

func TestUpdateTask(t *testing.T) {
	router := newTestRouter(t)
	task := createTask(t, router, map[string]interface{}{"title": "A"})
	tests := []struct {
		name     string
		id       string
		body     interface{}
		wantCode int
		wantErr  string
	}{
		{"update title", task.ID, map[string]interface{}{"title": "B"}, 200, ""},
		{"update status completed", task.ID, map[string]interface{}{"status": "completed"}, 200, ""},
		{"update priority and tags", task.ID, map[string]interface{}{"priority": "low", "tags": []string{"t"}}, 200, ""},
		{"not found", unknownID, map[string]interface{}{"title": "B"}, 404, "NOT_FOUND"},
		{"invalid status", task.ID, map[string]interface{}{"status": "bogus"}, 400, "VALIDATION_ERROR"},
		{"invalid priority", task.ID, map[string]interface{}{"priority": "bogus"}, 400, "VALIDATION_ERROR"},
		{"empty title", task.ID, map[string]interface{}{"title": ""}, 400, "VALIDATION_ERROR"},
		{"malformed json", task.ID, "{", 400, "VALIDATION_ERROR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, router, http.MethodPut, "/api/v1/tasks/"+tt.id, tt.body)
			require.Equal(t, tt.wantCode, w.Code, w.Body.String())
			if tt.wantErr != "" {
				assert.Equal(t, tt.wantErr, errCode(t, w))
			}
		})
	}
	w := do(t, router, http.MethodGet, "/api/v1/tasks/"+task.ID, nil)
	var got models.Task
	decode(t, w, &got)
	assert.Equal(t, "B", got.Title)
	assert.Equal(t, models.TaskStatusCompleted, got.Status)
	assert.NotNil(t, got.CompletedAt)
	assert.Equal(t, models.TaskPriorityLow, got.Priority)
}

func TestUpdateTaskStatus(t *testing.T) {
	router := newTestRouter(t)
	task := createTask(t, router, map[string]interface{}{"title": "A"})
	tests := []struct {
		name     string
		id       string
		body     interface{}
		wantCode int
		wantErr  string
	}{
		{"valid", task.ID, map[string]interface{}{"status": "in_progress"}, 200, ""},
		{"completed", task.ID, map[string]interface{}{"status": "completed"}, 200, ""},
		{"missing status", task.ID, map[string]interface{}{}, 400, "VALIDATION_ERROR"},
		{"invalid status", task.ID, map[string]interface{}{"status": "bogus"}, 400, "VALIDATION_ERROR"},
		{"not found", unknownID, map[string]interface{}{"status": "pending"}, 404, "NOT_FOUND"},
		{"malformed json", task.ID, "[", 400, "VALIDATION_ERROR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, router, http.MethodPatch, "/api/v1/tasks/"+tt.id+"/status", tt.body)
			require.Equal(t, tt.wantCode, w.Code, w.Body.String())
			if tt.wantErr != "" {
				assert.Equal(t, tt.wantErr, errCode(t, w))
				return
			}
			var got models.Task
			decode(t, w, &got)
			assert.Equal(t, task.ID, got.ID)
		})
	}
}

func TestDeleteTask(t *testing.T) {
	router := newTestRouter(t)
	task := createTask(t, router, map[string]interface{}{"title": "A"})

	w := do(t, router, http.MethodDelete, "/api/v1/tasks/"+task.ID, nil)
	assert.Equal(t, 204, w.Code)
	assert.Empty(t, w.Body.String())

	w = do(t, router, http.MethodDelete, "/api/v1/tasks/"+task.ID, nil)
	assert.Equal(t, 404, w.Code)
	assert.Equal(t, "NOT_FOUND", errCode(t, w))

	w = do(t, router, http.MethodGet, "/api/v1/tasks/"+task.ID, nil)
	assert.Equal(t, 404, w.Code)
}

func TestComments(t *testing.T) {
	router := newTestRouter(t)
	task := createTask(t, router, map[string]interface{}{"title": "A"})
	base := "/api/v1/tasks/" + task.ID + "/comments"

	w := do(t, router, http.MethodGet, base, nil)
	require.Equal(t, 200, w.Code)
	var list models.ListCommentsResponse
	decode(t, w, &list)
	assert.Equal(t, 0, list.Total)
	assert.NotNil(t, list.Comments)

	w = do(t, router, http.MethodPost, base, map[string]interface{}{"author": "bob", "body": "hi"})
	require.Equal(t, 201, w.Code, w.Body.String())
	var c models.Comment
	decode(t, w, &c)
	assert.Equal(t, task.ID, c.TaskID)
	assert.Equal(t, "bob", c.Author)

	w = do(t, router, http.MethodGet, base, nil)
	decode(t, w, &list)
	assert.Equal(t, 1, list.Total)

	w = do(t, router, http.MethodDelete, base+"/"+c.ID, nil)
	assert.Equal(t, 204, w.Code)

	w = do(t, router, http.MethodDelete, base+"/"+c.ID, nil)
	assert.Equal(t, 404, w.Code)
	assert.Equal(t, "NOT_FOUND", errCode(t, w))
}

func TestCommentErrors(t *testing.T) {
	router := newTestRouter(t)
	task := createTask(t, router, map[string]interface{}{"title": "A"})
	base := "/api/v1/tasks/" + task.ID + "/comments"
	tests := []struct {
		name     string
		method   string
		path     string
		body     interface{}
		wantCode int
		wantErr  string
	}{
		{"list unknown task", http.MethodGet, "/api/v1/tasks/" + unknownID + "/comments", nil, 404, "NOT_FOUND"},
		{"add unknown task", http.MethodPost, "/api/v1/tasks/" + unknownID + "/comments", map[string]interface{}{"author": "a", "body": "b"}, 404, "NOT_FOUND"},
		{"delete unknown task", http.MethodDelete, "/api/v1/tasks/" + unknownID + "/comments/" + unknownID, nil, 404, "NOT_FOUND"},
		{"missing author", http.MethodPost, base, map[string]interface{}{"body": "b"}, 400, "VALIDATION_ERROR"},
		{"missing body", http.MethodPost, base, map[string]interface{}{"author": "a"}, 400, "VALIDATION_ERROR"},
		{"author too long", http.MethodPost, base, map[string]interface{}{"author": string(bytes.Repeat([]byte("a"), 101)), "body": "b"}, 400, "VALIDATION_ERROR"},
		{"body too long", http.MethodPost, base, map[string]interface{}{"author": "a", "body": string(bytes.Repeat([]byte("b"), 5001))}, 400, "VALIDATION_ERROR"},
		{"malformed json", http.MethodPost, base, "oops", 400, "VALIDATION_ERROR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, router, tt.method, tt.path, tt.body)
			require.Equal(t, tt.wantCode, w.Code, w.Body.String())
			assert.Equal(t, tt.wantErr, errCode(t, w))
		})
	}
}

// Intentional tightening introduced with validation; see README "Validation".
func TestValidationTightening(t *testing.T) {
	router := newTestRouter(t)
	task := createTask(t, router, map[string]interface{}{"title": "A"})
	tests := []struct {
		name      string
		method    string
		path      string
		body      interface{}
		wantField string
	}{
		{"non-uuid task id", http.MethodGet, "/api/v1/tasks/not-a-uuid", nil, "id"},
		{"non-uuid on put", http.MethodPut, "/api/v1/tasks/nope", map[string]interface{}{"title": "x"}, "id"},
		{"non-uuid on patch", http.MethodPatch, "/api/v1/tasks/nope/status", map[string]interface{}{"status": "pending"}, "id"},
		{"non-uuid on delete", http.MethodDelete, "/api/v1/tasks/nope", nil, "id"},
		{"non-uuid on comments", http.MethodGet, "/api/v1/tasks/nope/comments", nil, "id"},
		{"non-uuid comment id", http.MethodDelete, "/api/v1/tasks/" + task.ID + "/comments/x", nil, "commentId"},
		{"unknown status filter", http.MethodGet, "/api/v1/tasks?status=bogus", nil, "status"},
		{"unknown sort order", http.MethodGet, "/api/v1/tasks?sort_order=bogus", nil, "sort_order"},
		{"bad page token", http.MethodGet, "/api/v1/tasks?page_token=abc", nil, "page_token"},
		{"negative page token", http.MethodGet, "/api/v1/tasks?page_token=-1", nil, "page_token"},
		{"blank tag filter", http.MethodGet, "/api/v1/tasks?tags=a,,b", nil, "tags"},
		{"missing q", http.MethodGet, "/api/v1/tasks/search", nil, "q"},
		{"long q", http.MethodGet, "/api/v1/tasks/search?q=" + string(bytes.Repeat([]byte("a"), 201)), nil, "q"},
		{"invalid create priority", http.MethodPost, "/api/v1/tasks", map[string]interface{}{"title": "A", "priority": "urgent"}, "priority"},
		{"blank tag on create", http.MethodPost, "/api/v1/tasks", map[string]interface{}{"title": "A", "tags": []string{" "}}, "tags[0]"},
		{"comma tag on create", http.MethodPost, "/api/v1/tasks", map[string]interface{}{"title": "A", "tags": []string{"a,b"}}, "tags[0]"},
		{"too many tags", http.MethodPost, "/api/v1/tasks", map[string]interface{}{"title": "A", "tags": make([]string, 21)}, "tags"},
		{"long tag on update", http.MethodPut, "/api/v1/tasks/" + task.ID, map[string]interface{}{"tags": []string{string(bytes.Repeat([]byte("t"), 51))}}, "tags[0]"},
		{"invalid status on put", http.MethodPut, "/api/v1/tasks/" + task.ID, map[string]interface{}{"status": "bogus"}, "status"},
		{"invalid status on patch", http.MethodPatch, "/api/v1/tasks/" + task.ID + "/status", map[string]interface{}{"status": "bogus"}, "status"},
		{"missing status on patch", http.MethodPatch, "/api/v1/tasks/" + task.ID + "/status", map[string]interface{}{}, "status"},
		{"wrong type", http.MethodPost, "/api/v1/tasks", map[string]interface{}{"title": 5}, "title"},
		{"missing author", http.MethodPost, "/api/v1/tasks/" + task.ID + "/comments", map[string]interface{}{"body": "b"}, "author"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, router, tt.method, tt.path, tt.body)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			var resp struct {
				Error struct {
					Code    string
					Message string
					Details []map[string]string
				}
			}
			decode(t, w, &resp)
			assert.Equal(t, "VALIDATION_ERROR", resp.Error.Code)
			require.NotEmpty(t, resp.Error.Details, w.Body.String())
			assert.Equal(t, tt.wantField, resp.Error.Details[0]["field"])
			assert.NotEmpty(t, resp.Error.Details[0]["message"])
		})
	}
}

func TestMalformedBodyHasNoInternalDetail(t *testing.T) {
	router := newTestRouter(t)
	w := do(t, router, http.MethodPost, "/api/v1/tasks", "{not json")
	require.Equal(t, 400, w.Code)
	assert.NotContains(t, w.Body.String(), "invalid character")
	assert.Contains(t, w.Body.String(), "malformed JSON")
	w = do(t, router, http.MethodPost, "/api/v1/tasks", "")
	assert.Equal(t, 400, w.Code)
}

func TestNoRouteAndNoMethodUseEnvelope(t *testing.T) {
	router := newTestRouter(t)
	w := do(t, router, http.MethodGet, "/nope", nil)
	assert.Equal(t, 404, w.Code)
	assert.Equal(t, "NOT_FOUND", errCode(t, w))

	w = do(t, router, http.MethodPost, "/health", nil)
	assert.Equal(t, 405, w.Code)
	assert.Equal(t, "METHOD_NOT_ALLOWED", errCode(t, w))
}

func TestRespondErrorMapping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name     string
		err      error
		wantCode int
		wantBody string
	}{
		{"not found", fmt.Errorf("ctx: %w", apperr.NotFound("thing %d missing", 1)), 404, "thing 1 missing"},
		{"validation", apperr.Validation("bad"), 400, "bad"},
		{"unknown hides detail", errors.New("db password=secret"), 500, "internal server error"},
		{"bare sentinel hides detail", apperr.ErrNotFound, 500, "internal server error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			respondError(c, tt.err)
			assert.Equal(t, tt.wantCode, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantBody)
			assert.NotContains(t, w.Body.String(), "secret")
		})
	}
}
