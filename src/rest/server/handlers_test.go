package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/services"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validUUID = "123e4567-e89b-12d3-a456-426614174000"

func newRouter(allowedOrigin string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	ts := services.NewTaskServiceWithRepo(services.NewMemoryTaskRepository())
	cs := services.NewCommentService(ts)
	r := gin.New()
	r.Use(CORS(allowedOrigin))
	NewHandler(ts, cs).RegisterRoutes(r)
	return r
}

func do(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

type errBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details []struct {
			Field   string `json:"field"`
			Message string `json:"message"`
		} `json:"details"`
	} `json:"error"`
}

func decodeErr(t *testing.T, w *httptest.ResponseRecorder) errBody {
	t.Helper()
	var e errBody
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &e), w.Body.String())
	return e
}

func createTask(t *testing.T, r http.Handler, body string) models.Task {
	t.Helper()
	w := do(r, "POST", "/api/v1/tasks", body)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var task models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))
	return task
}

func TestHandlers_Validation400(t *testing.T) {
	r := newRouter("*")
	task := createTask(t, r, `{"title":"x"}`)
	base := "/api/v1/tasks/" + task.ID

	tests := []struct {
		name      string
		method    string
		path      string
		body      string
		wantField string
	}{
		{"create blank title", "POST", "/api/v1/tasks", `{"title":"   "}`, "title"},
		{"create missing title", "POST", "/api/v1/tasks", `{}`, "title"},
		{"create bad priority", "POST", "/api/v1/tasks", `{"title":"a","priority":"urgent"}`, "priority"},
		{"create past due", "POST", "/api/v1/tasks", `{"title":"a","due_date":"2000-01-01T00:00:00Z"}`, "due_date"},
		{"create bad tag", "POST", "/api/v1/tasks", `{"title":"a","tags":["ok","bad tag"]}`, "tags[1]"},
		{"create wrong type", "POST", "/api/v1/tasks", `{"title":5}`, "title"},
		{"create malformed json", "POST", "/api/v1/tasks", `{`, ""},
		{"create empty body", "POST", "/api/v1/tasks", ``, ""},
		{"update bad status", "PUT", base, `{"status":"done"}`, "status"},
		{"update bad priority", "PUT", base, `{"priority":"x"}`, "priority"},
		{"update blank title", "PUT", base, `{"title":""}`, "title"},
		{"update past due", "PUT", base, `{"due_date":"2000-01-01T00:00:00Z"}`, "due_date"},
		{"status bad", "PATCH", base + "/status", `{"status":"nope"}`, "status"},
		{"status missing", "PATCH", base + "/status", `{}`, "status"},
		{"get bad uuid", "GET", "/api/v1/tasks/not-a-uuid", "", "id"},
		{"put bad uuid", "PUT", "/api/v1/tasks/not-a-uuid", `{}`, "id"},
		{"patch bad uuid", "PATCH", "/api/v1/tasks/nope/status", `{"status":"pending"}`, "id"},
		{"delete bad uuid", "DELETE", "/api/v1/tasks/nope", "", "id"},
		{"comments list bad uuid", "GET", "/api/v1/tasks/nope/comments", "", "id"},
		{"comments add bad uuid", "POST", "/api/v1/tasks/nope/comments", `{"author":"a","body":"b"}`, "id"},
		{"comment delete bad task uuid", "DELETE", "/api/v1/tasks/nope/comments/" + validUUID, "", "id"},
		{"comment delete bad comment uuid", "DELETE", base + "/comments/nope", "", "commentId"},
		{"comment missing body", "POST", base + "/comments", `{"author":"a"}`, "body"},
		{"list page_size 0", "GET", "/api/v1/tasks?page_size=0", "", "page_size"},
		{"list page_size 101", "GET", "/api/v1/tasks?page_size=101", "", "page_size"},
		{"list page_size non numeric", "GET", "/api/v1/tasks?page_size=abc", "", ""},
		{"list negative token", "GET", "/api/v1/tasks?page_token=-1", "", "page_token"},
		{"list non numeric token", "GET", "/api/v1/tasks?page_token=abc", "", "page_token"},
		{"list bad status", "GET", "/api/v1/tasks?status=bogus", "", "status"},
		{"list bad sort", "GET", "/api/v1/tasks?sort_order=bogus", "", "sort_order"},
		{"list blank tag entry", "GET", "/api/v1/tasks?tags=a,,b", "", "tags"},
		{"search missing q", "GET", "/api/v1/tasks/search", "", "q"},
		{"search blank q", "GET", "/api/v1/tasks/search?q=%20%20", "", "q"},
		{"search page_size 101", "GET", "/api/v1/tasks/search?q=x&page_size=101", "", "page_size"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(r, tt.method, tt.path, tt.body)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			e := decodeErr(t, w)
			assert.Equal(t, "VALIDATION_ERROR", e.Error.Code)
			require.NotEmpty(t, e.Error.Details)
			if tt.wantField != "" {
				assert.Equal(t, tt.wantField, e.Error.Details[0].Field)
			}
			for _, d := range e.Error.Details {
				assert.NotContains(t, d.Message, "failed validation")
				assert.NotEmpty(t, d.Message)
			}
		})
	}
}

func TestHandlers_ErrorMessagesReadable(t *testing.T) {
	r := newRouter("*")
	e := decodeErr(t, do(r, "POST", "/api/v1/tasks", `{"title":"a","priority":"urgent"}`))
	assert.Equal(t, "must be one of: low, medium, high, critical", e.Error.Details[0].Message)

	e = decodeErr(t, do(r, "POST", "/api/v1/tasks", `{}`))
	assert.Equal(t, "is required", e.Error.Details[0].Message)

	e = decodeErr(t, do(r, "GET", "/api/v1/tasks?page_size=101", ""))
	assert.Equal(t, "must be at most 100", e.Error.Details[0].Message)
}

func TestHandlers_NotFoundAndSuccess(t *testing.T) {
	r := newRouter("*")

	w := do(r, "GET", "/api/v1/tasks/"+validUUID, "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "NOT_FOUND", decodeErr(t, w).Error.Code)

	task := createTask(t, r, `{"title":"hello","tags":["a"],"priority":"high"}`)
	assert.Equal(t, "high", string(task.Priority))
	base := "/api/v1/tasks/" + task.ID

	w = do(r, "GET", base, "")
	assert.Equal(t, http.StatusOK, w.Code)

	w = do(r, "PATCH", base+"/status", `{"status":"completed"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "completed_at")

	w = do(r, "PATCH", base+"/status", `{"status":"pending"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "completed_at")

	w = do(r, "PUT", base, `{"title":"new","tags":["b"]}`)
	require.Equal(t, http.StatusOK, w.Code)

	w = do(r, "POST", base+"/comments", `{"author":"a","body":"b"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	var c models.Comment
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &c))
	assert.Equal(t, http.StatusOK, do(r, "GET", base+"/comments", "").Code)
	assert.Equal(t, http.StatusNoContent, do(r, "DELETE", base+"/comments/"+c.ID, "").Code)
	assert.Equal(t, http.StatusNotFound, do(r, "DELETE", base+"/comments/"+c.ID, "").Code)

	w = do(r, "GET", "/api/v1/tasks?page_token=500", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"tasks":null`)

	w = do(r, "GET", "/api/v1/tasks/search?q=%20NEW%20", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"query":"NEW"`)

	assert.Equal(t, http.StatusOK, do(r, "GET", "/api/v1/tasks/stats", "").Code)
	assert.Equal(t, http.StatusOK, do(r, "GET", "/health", "").Code)
	assert.Equal(t, http.StatusNoContent, do(r, "DELETE", base, "").Code)
	assert.Equal(t, http.StatusNotFound, do(r, "DELETE", base, "").Code)
}

func TestCORS(t *testing.T) {
	r := newRouter("*")
	w := do(r, "OPTIONS", "/api/v1/tasks", "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))

	r = newRouter("https://example.com")
	w = do(r, "GET", "/health", "")
	assert.Equal(t, "https://example.com", w.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "Origin", w.Header().Get("Vary"))

	r = newRouter("")
	assert.Equal(t, "*", do(r, "GET", "/health", "").Header().Get("Access-Control-Allow-Origin"))
}
