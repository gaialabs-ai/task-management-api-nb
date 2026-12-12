package server_test

// Characterization tests: these pin the CURRENT externally visible behavior
// of the REST API (status codes, error codes, response shapes) so later
// milestones can prove backward compatibility. Where current behavior looks
// like a quirk or latent bug it is pinned on purpose and called out in a
// comment; do not "fix" these tests without a deliberate behavior change.

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	seedTitle1 = "Implement Go REST API"
	seedTitle2 = "Add gRPC support"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// newRouter builds a router backed by a fresh task service (2 seeded tasks).
func newRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	return server.NewRouter(services.NewTaskService(), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// do performs a request against the router. A non-empty body is sent as JSON.
func do(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decodeBody[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &v), "body: %s", w.Body.String())
	return v
}

// requireError asserts the status and error code of a standard error envelope.
func requireError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) models.ErrorResponse {
	t.Helper()
	require.Equal(t, status, w.Code, "body: %s", w.Body.String())
	e := decodeBody[models.ErrorResponse](t, w)
	assert.Equal(t, code, e.Error.Code)
	assert.NotEmpty(t, e.Error.Message)
	return e
}

func listTasks(t *testing.T, r http.Handler, query string) models.ListTasksResponse {
	t.Helper()
	path := "/api/v1/tasks"
	if query != "" {
		path += "?" + query
	}
	w := do(r, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	return decodeBody[models.ListTasksResponse](t, w)
}

func taskIDByTitle(t *testing.T, r http.Handler, title string) string {
	t.Helper()
	for _, task := range listTasks(t, r, "").Tasks {
		if task.Title == title {
			return task.ID
		}
	}
	require.FailNow(t, "task not found by title", title)
	return ""
}

func createTask(t *testing.T, r http.Handler, body string) models.Task {
	t.Helper()
	w := do(r, http.MethodPost, "/api/v1/tasks", body)
	require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())
	return decodeBody[models.Task](t, w)
}

func titles(tasks []models.Task) []string {
	out := make([]string, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, task.Title)
	}
	return out
}

// ---------------------------------------------------------------------------
// health, CORS, routing
// ---------------------------------------------------------------------------

func TestCharacterization_Health(t *testing.T) {
	r := newRouter()
	w := do(r, http.MethodGet, "/health", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "application/json")

	body := decodeBody[map[string]interface{}](t, w)
	assert.Equal(t, "healthy", body["status"])
	assert.Equal(t, "task-api-go", body["service"])
	assert.Equal(t, "1.1.0", body["version"])

	ts, ok := body["timestamp"].(string)
	require.True(t, ok, "timestamp must be a string")
	_, err := time.Parse(time.RFC3339, ts)
	assert.NoError(t, err)

	process, ok := body["process"].(map[string]interface{})
	require.True(t, ok, "process must be an object")
	for _, key := range []string{"owner", "hostname", "pid", "uptime", "go_version"} {
		assert.Contains(t, process, key)
	}
}

func TestCharacterization_CORS(t *testing.T) {
	r := newRouter()

	t.Run("headers on normal response", func(t *testing.T) {
		w := do(r, http.MethodGet, "/health", "")
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))
		assert.Equal(t, "GET, POST, PUT, PATCH, DELETE, OPTIONS", w.Header().Get("Access-Control-Allow-Methods"))
		assert.Equal(t, "Origin, Content-Type, Accept, Authorization", w.Header().Get("Access-Control-Allow-Headers"))
	})

	t.Run("preflight returns 204 with empty body", func(t *testing.T) {
		w := do(r, http.MethodOptions, "/api/v1/tasks", "")
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Empty(t, w.Body.String())
		assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))
	})
}

func TestCharacterization_UnknownRoutesReturn404(t *testing.T) {
	r := newRouter()
	tests := []struct {
		name   string
		method string
		path   string
	}{
		{"unknown root path", http.MethodGet, "/nope"},
		{"unknown api path", http.MethodGet, "/api/v1/unknown"},
		{"no v0 prefix", http.MethodGet, "/api/tasks"},
		{"delete on collection", http.MethodDelete, "/api/v1/tasks"},
		{"put on collection", http.MethodPut, "/api/v1/tasks"},
		{"patch without status segment", http.MethodPatch, "/api/v1/tasks/abc"},
		{"post to health", http.MethodPost, "/health"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(r, tt.method, tt.path, "")
			assert.Equal(t, http.StatusNotFound, w.Code)
		})
	}
}

// ---------------------------------------------------------------------------
// list tasks
// ---------------------------------------------------------------------------

func TestCharacterization_ListTasks_QueryTable(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantTotal  int
		wantCount  int
	}{
		{"default returns both seeded tasks", "", http.StatusOK, 2, 2},
		{"explicit page_size", "page_size=100", http.StatusOK, 2, 2},
		{"page_size 1 limits page but not total", "page_size=1", http.StatusOK, 2, 1},
		{"filter status pending", "status=pending", http.StatusOK, 2, 2},
		{"filter status with no matches", "status=completed", http.StatusOK, 0, 0},
		{"unknown status filter is not validated", "status=bogus", http.StatusOK, 0, 0},
		{"filter single tag", "tags=go", http.StatusOK, 2, 2},
		{"filter multiple tags requires all", "tags=go,rest", http.StatusOK, 1, 1},
		{"filter tags trims whitespace", "tags=go,%20grpc", http.StatusOK, 1, 1},
		{"filter tag no match", "tags=missing", http.StatusOK, 0, 0},
		{"filter assigned_to no match", "assigned_to=nobody", http.StatusOK, 0, 0},
		{"unknown sort order is ignored", "sort_order=bogus", http.StatusOK, 2, 2},
		{"page_size 0 rejected", "page_size=0", http.StatusBadRequest, 0, 0},
		{"page_size negative rejected", "page_size=-1", http.StatusBadRequest, 0, 0},
		{"page_size above 100 rejected", "page_size=101", http.StatusBadRequest, 0, 0},
		{"page_size non-numeric rejected", "page_size=abc", http.StatusBadRequest, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRouter()
			path := "/api/v1/tasks"
			if tt.query != "" {
				path += "?" + tt.query
			}
			w := do(r, http.MethodGet, path, "")
			if tt.wantStatus != http.StatusOK {
				requireError(t, w, tt.wantStatus, "VALIDATION_ERROR")
				return
			}
			require.Equal(t, http.StatusOK, w.Code)
			resp := decodeBody[models.ListTasksResponse](t, w)
			assert.Equal(t, tt.wantTotal, resp.TotalCount)
			assert.Len(t, resp.Tasks, tt.wantCount)
		})
	}
}

func TestCharacterization_ListTasks_SeededShape(t *testing.T) {
	r := newRouter()
	resp := listTasks(t, r, "sort_order=priority_desc")
	require.Len(t, resp.Tasks, 2)

	first := resp.Tasks[0]
	assert.Equal(t, seedTitle1, first.Title)
	assert.Equal(t, "Create REST API with Gin framework", first.Description)
	assert.Equal(t, models.TaskStatusPending, first.Status)
	assert.Equal(t, models.TaskPriorityHigh, first.Priority)
	assert.Equal(t, []string{"go", "rest", "api"}, first.Tags)
	assert.Equal(t, "system", first.CreatedBy)
	assert.NotEmpty(t, first.ID)
	assert.False(t, first.CreatedAt.IsZero())
	assert.Nil(t, first.AssignedTo)
	assert.Nil(t, first.DueDate)
	assert.Nil(t, first.CompletedAt)

	second := resp.Tasks[1]
	assert.Equal(t, seedTitle2, second.Title)
	assert.Equal(t, models.TaskPriorityMedium, second.Priority)
	assert.Equal(t, []string{"go", "grpc", "protobuf"}, second.Tags)
}

func TestCharacterization_ListTasks_SortOrders(t *testing.T) {
	tests := []struct {
		name  string
		order string
		want  []string
	}{
		{"priority descending", "priority_desc", []string{seedTitle1, seedTitle2}},
		{"priority ascending", "priority_asc", []string{seedTitle2, seedTitle1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRouter()
			resp := listTasks(t, r, "sort_order="+tt.order)
			assert.Equal(t, tt.want, titles(resp.Tasks))
		})
	}
}

func TestCharacterization_ListTasks_FilterByAssigneeAndStatusAfterMutation(t *testing.T) {
	r := newRouter()
	created := createTask(t, r, `{"title":"Assigned task","assigned_to":"alice","priority":"low"}`)
	require.NotNil(t, created.AssignedTo)
	assert.Equal(t, "alice", *created.AssignedTo)

	byAssignee := listTasks(t, r, "assigned_to=alice")
	assert.Equal(t, 1, byAssignee.TotalCount)
	require.Len(t, byAssignee.Tasks, 1)
	assert.Equal(t, created.ID, byAssignee.Tasks[0].ID)

	w := do(r, http.MethodPatch, "/api/v1/tasks/"+created.ID+"/status", `{"status":"in_progress"}`)
	require.Equal(t, http.StatusOK, w.Code)

	byStatus := listTasks(t, r, "status=in_progress")
	assert.Equal(t, 1, byStatus.TotalCount)
	require.Len(t, byStatus.Tasks, 1)
	assert.Equal(t, created.ID, byStatus.Tasks[0].ID)
	assert.Equal(t, 2, listTasks(t, r, "status=pending").TotalCount)
	assert.Equal(t, 3, listTasks(t, r, "").TotalCount)
}

func TestCharacterization_ListTasks_PaginationTokens(t *testing.T) {
	t.Run("first page carries next token that is the next offset", func(t *testing.T) {
		r := newRouter()
		page1 := listTasks(t, r, "page_size=1&sort_order=priority_desc")
		assert.Equal(t, 2, page1.TotalCount)
		assert.Equal(t, "1", page1.NextPageToken)
		assert.Equal(t, []string{seedTitle1}, titles(page1.Tasks))

		page2 := listTasks(t, r, "page_size=1&sort_order=priority_desc&page_token="+page1.NextPageToken)
		assert.Equal(t, 2, page2.TotalCount)
		assert.Equal(t, "", page2.NextPageToken)
		assert.Equal(t, []string{seedTitle2}, titles(page2.Tasks))
	})

	t.Run("last page omits next_page_token key", func(t *testing.T) {
		r := newRouter()
		w := do(r, http.MethodGet, "/api/v1/tasks", "")
		require.Equal(t, http.StatusOK, w.Code)
		raw := decodeBody[map[string]interface{}](t, w)
		assert.NotContains(t, raw, "next_page_token")
		assert.Contains(t, raw, "total_count")
		assert.Contains(t, raw, "tasks")
	})

	t.Run("non numeric token is ignored and starts at the beginning", func(t *testing.T) {
		r := newRouter()
		resp := listTasks(t, r, "page_token=abc")
		assert.Len(t, resp.Tasks, 2)
		assert.Equal(t, "", resp.NextPageToken)
	})

	t.Run("token at or beyond total yields null tasks", func(t *testing.T) {
		r := newRouter()
		for _, token := range []string{"2", "5"} {
			w := do(r, http.MethodGet, "/api/v1/tasks?page_token="+token, "")
			require.Equal(t, http.StatusOK, w.Code)
			raw := decodeBody[map[string]interface{}](t, w)
			assert.Nil(t, raw["tasks"], "tasks is JSON null (not []) when page is empty")
			assert.EqualValues(t, 2, raw["total_count"])
			assert.NotContains(t, raw, "next_page_token")
		}
	})

	t.Run("token pages are consistent with total", func(t *testing.T) {
		r := newRouter()
		for i := 0; i < 3; i++ {
			createTask(t, r, fmt.Sprintf(`{"title":"extra %d"}`, i))
		}
		page1 := listTasks(t, r, "page_size=2&sort_order=priority_desc")
		assert.Equal(t, 5, page1.TotalCount)
		assert.Len(t, page1.Tasks, 2)
		assert.Equal(t, "2", page1.NextPageToken)
		page2 := listTasks(t, r, "page_size=2&sort_order=priority_desc&page_token=2")
		assert.Len(t, page2.Tasks, 2)
		assert.Equal(t, "4", page2.NextPageToken)
		page3 := listTasks(t, r, "page_size=2&sort_order=priority_desc&page_token=4")
		assert.Len(t, page3.Tasks, 1)
		assert.Equal(t, "", page3.NextPageToken)
	})

	t.Run("negative token currently panics and Recovery returns 500", func(t *testing.T) {
		// Latent bug pinned on purpose: a negative offset slices out of range.
		r := newRouter()
		w := do(r, http.MethodGet, "/api/v1/tasks?page_token=-1", "")
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// ---------------------------------------------------------------------------
// search and stats
// ---------------------------------------------------------------------------

func TestCharacterization_Search(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantTotal  int
		wantTitles []string
	}{
		{"matches title/description/tag ranked by score", "q=go", http.StatusOK, 2, []string{seedTitle1, seedTitle2}},
		{"case insensitive", "q=GO", http.StatusOK, 2, []string{seedTitle1, seedTitle2}},
		{"single match on title", "q=grpc", http.StatusOK, 1, []string{seedTitle2}},
		{"match on description only", "q=framework", http.StatusOK, 1, []string{seedTitle1}},
		{"match on tag only", "q=protobuf", http.StatusOK, 1, []string{seedTitle2}},
		{"no matches", "q=zzzzzz", http.StatusOK, 0, []string{}},
		{"page_size limits results but not total", "q=go&page_size=1", http.StatusOK, 2, []string{seedTitle1}},
		{"missing q", "", http.StatusBadRequest, 0, nil},
		{"empty q", "q=", http.StatusBadRequest, 0, nil},
		{"page_size 0 rejected", "q=go&page_size=0", http.StatusBadRequest, 0, nil},
		{"page_size above 100 rejected", "q=go&page_size=101", http.StatusBadRequest, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRouter()
			path := "/api/v1/tasks/search"
			if tt.query != "" {
				path += "?" + tt.query
			}
			w := do(r, http.MethodGet, path, "")
			if tt.wantStatus != http.StatusOK {
				e := requireError(t, w, tt.wantStatus, "VALIDATION_ERROR")
				assert.Equal(t, "Query parameter 'q' is required", e.Error.Message)
				return
			}
			require.Equal(t, http.StatusOK, w.Code)
			resp := decodeBody[models.SearchTasksResponse](t, w)
			assert.Equal(t, tt.wantTotal, resp.TotalCount)
			assert.Equal(t, tt.wantTitles, titles(resp.Tasks))
			assert.NotEmpty(t, resp.Query)
		})
	}
}

func TestCharacterization_Search_EmptyResultIsEmptyArray(t *testing.T) {
	r := newRouter()
	w := do(r, http.MethodGet, "/api/v1/tasks/search?q=zzzzzz", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"tasks":[],"total_count":0,"query":"zzzzzz"}`, w.Body.String())
}

func TestCharacterization_Stats(t *testing.T) {
	t.Run("seeded data has stable zero-filled shape", func(t *testing.T) {
		r := newRouter()
		w := do(r, http.MethodGet, "/api/v1/tasks/stats", "")
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{
			"total": 2,
			"by_status": {"pending":2,"in_progress":0,"completed":0,"cancelled":0,"on_hold":0},
			"by_priority": {"low":0,"medium":1,"high":1,"critical":0}
		}`, w.Body.String())
	})

	t.Run("reflects creates, status changes and deletes", func(t *testing.T) {
		r := newRouter()
		created := createTask(t, r, `{"title":"Crit","priority":"critical"}`)
		id := taskIDByTitle(t, r, seedTitle1)
		require.Equal(t, http.StatusOK, do(r, http.MethodPatch, "/api/v1/tasks/"+id+"/status", `{"status":"completed"}`).Code)

		stats := decodeBody[models.TaskStats](t, do(r, http.MethodGet, "/api/v1/tasks/stats", ""))
		assert.Equal(t, 3, stats.Total)
		assert.Equal(t, 1, stats.ByStatus[models.TaskStatusCompleted])
		assert.Equal(t, 2, stats.ByStatus[models.TaskStatusPending])
		assert.Equal(t, 1, stats.ByPriority[models.TaskPriorityCritical])

		require.Equal(t, http.StatusNoContent, do(r, http.MethodDelete, "/api/v1/tasks/"+created.ID, "").Code)
		stats = decodeBody[models.TaskStats](t, do(r, http.MethodGet, "/api/v1/tasks/stats", ""))
		assert.Equal(t, 2, stats.Total)
		assert.Equal(t, 0, stats.ByPriority[models.TaskPriorityCritical])
	})
}

// ---------------------------------------------------------------------------
// create task
// ---------------------------------------------------------------------------

func TestCharacterization_CreateTask_Success(t *testing.T) {
	t.Run("minimal body applies defaults", func(t *testing.T) {
		r := newRouter()
		w := do(r, http.MethodPost, "/api/v1/tasks", `{"title":"Minimal"}`)
		require.Equal(t, http.StatusCreated, w.Code)
		task := decodeBody[models.Task](t, w)
		assert.Equal(t, "/api/v1/tasks/"+task.ID, w.Header().Get("Location"))
		assert.NotEmpty(t, task.ID)
		assert.Equal(t, "Minimal", task.Title)
		assert.Equal(t, "", task.Description)
		assert.Equal(t, models.TaskStatusPending, task.Status)
		assert.Equal(t, models.TaskPriorityMedium, task.Priority)
		assert.Equal(t, "system", task.CreatedBy)
		assert.NotNil(t, task.Tags)
		assert.Empty(t, task.Tags)
		assert.Nil(t, task.AssignedTo)
		assert.Nil(t, task.DueDate)
		assert.Nil(t, task.CompletedAt)
		assert.False(t, task.CreatedAt.IsZero())

		raw := decodeBody[map[string]interface{}](t, w)
		assert.Equal(t, []interface{}{}, raw["tags"], "tags serializes as [] not null")
		assert.NotContains(t, raw, "assigned_to")
		assert.NotContains(t, raw, "due_date")
		assert.NotContains(t, raw, "completed_at")
	})

	t.Run("full body", func(t *testing.T) {
		r := newRouter()
		task := createTask(t, r, `{
			"title":"Full","description":"desc","priority":"critical",
			"tags":["a","b"],"assigned_to":"bob","due_date":"2030-01-02T03:04:05Z"}`)
		assert.Equal(t, "Full", task.Title)
		assert.Equal(t, "desc", task.Description)
		assert.Equal(t, models.TaskPriorityCritical, task.Priority)
		assert.Equal(t, []string{"a", "b"}, task.Tags)
		require.NotNil(t, task.AssignedTo)
		assert.Equal(t, "bob", *task.AssignedTo)
		require.NotNil(t, task.DueDate)
		assert.True(t, task.DueDate.Equal(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)))

		// created task is visible via GET and list
		got := decodeBody[models.Task](t, do(r, http.MethodGet, "/api/v1/tasks/"+task.ID, ""))
		assert.Equal(t, task.ID, got.ID)
		assert.Equal(t, 3, listTasks(t, r, "").TotalCount)
	})

	t.Run("client supplied status and id are ignored", func(t *testing.T) {
		r := newRouter()
		task := createTask(t, r, `{"title":"Ignore","status":"completed","id":"custom-id"}`)
		assert.Equal(t, models.TaskStatusPending, task.Status)
		assert.NotEqual(t, "custom-id", task.ID)
	})
}

func TestCharacterization_CreateTask_Validation(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantMessage string // substring; empty means only the code is asserted
	}{
		{"empty body", ``, ""},
		{"malformed json", `{"title":`, ""},
		{"json array instead of object", `[]`, ""},
		{"missing title", `{"description":"no title"}`, "Title"},
		{"empty title", `{"title":""}`, "Title"},
		{"title too long", `{"title":"` + strings.Repeat("a", 201) + `"}`, "Title"},
		{"wrong type for title", `{"title":123}`, ""},
		{"invalid due_date", `{"title":"x","due_date":"tomorrow"}`, ""},
		{"invalid priority", `{"title":"x","priority":"urgent"}`, "invalid priority: urgent"},
		{"priority is case sensitive", `{"title":"x","priority":"HIGH"}`, "invalid priority: HIGH"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRouter()
			w := do(r, http.MethodPost, "/api/v1/tasks", tt.body)
			e := requireError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
			if tt.wantMessage != "" {
				assert.Contains(t, e.Error.Message, tt.wantMessage)
			}
			assert.Equal(t, 2, listTasks(t, r, "").TotalCount, "no task is created on failure")
		})
	}
}

func TestCharacterization_CreateTask_TitleAtMaxLengthAccepted(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"`+strings.Repeat("a", 200)+`"}`)
	assert.Len(t, task.Title, 200)
}

// ---------------------------------------------------------------------------
// get task
// ---------------------------------------------------------------------------

func TestCharacterization_GetTask(t *testing.T) {
	r := newRouter()
	id := taskIDByTitle(t, r, seedTitle1)

	t.Run("found", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks/"+id, "")
		require.Equal(t, http.StatusOK, w.Code)
		task := decodeBody[models.Task](t, w)
		assert.Equal(t, id, task.ID)
		assert.Equal(t, seedTitle1, task.Title)
	})

	t.Run("not found", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks/does-not-exist", "")
		e := requireError(t, w, http.StatusNotFound, "NOT_FOUND")
		assert.Equal(t, "task with ID does-not-exist not found", e.Error.Message)
	})

	t.Run("reserved path segments are not treated as ids", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/tasks/stats", "").Code)
		assert.Equal(t, http.StatusBadRequest, do(r, http.MethodGet, "/api/v1/tasks/search", "").Code)
	})
}

// ---------------------------------------------------------------------------
// update task (PUT)
// ---------------------------------------------------------------------------

func TestCharacterization_UpdateTask(t *testing.T) {
	tests := []struct {
		name       string
		useID      string // empty means use the seeded task id
		body       string
		wantStatus int
		wantCode   string
		check      func(t *testing.T, task models.Task)
	}{
		{
			name: "update title and description", body: `{"title":"New title","description":"New desc"}`,
			wantStatus: http.StatusOK,
			check: func(t *testing.T, task models.Task) {
				assert.Equal(t, "New title", task.Title)
				assert.Equal(t, "New desc", task.Description)
				assert.Equal(t, models.TaskPriorityHigh, task.Priority, "untouched field is preserved")
			},
		},
		{
			name: "empty object is a no-op", body: `{}`, wantStatus: http.StatusOK,
			check: func(t *testing.T, task models.Task) {
				assert.Equal(t, seedTitle1, task.Title)
				assert.Equal(t, models.TaskStatusPending, task.Status)
			},
		},
		{
			name: "update priority tags assignee due date", body: `{"priority":"low","tags":["x"],"assigned_to":"carol","due_date":"2031-05-06T07:08:09Z"}`,
			wantStatus: http.StatusOK,
			check: func(t *testing.T, task models.Task) {
				assert.Equal(t, models.TaskPriorityLow, task.Priority)
				assert.Equal(t, []string{"x"}, task.Tags)
				require.NotNil(t, task.AssignedTo)
				assert.Equal(t, "carol", *task.AssignedTo)
				require.NotNil(t, task.DueDate)
				assert.True(t, task.DueDate.Equal(time.Date(2031, 5, 6, 7, 8, 9, 0, time.UTC)))
			},
		},
		{
			name: "completing sets completed_at", body: `{"status":"completed"}`, wantStatus: http.StatusOK,
			check: func(t *testing.T, task models.Task) {
				assert.Equal(t, models.TaskStatusCompleted, task.Status)
				assert.NotNil(t, task.CompletedAt)
			},
		},
		{
			name: "non-completed status leaves completed_at unset", body: `{"status":"on_hold"}`, wantStatus: http.StatusOK,
			check: func(t *testing.T, task models.Task) {
				assert.Equal(t, models.TaskStatusOnHold, task.Status)
				assert.Nil(t, task.CompletedAt)
			},
		},
		{name: "invalid status", body: `{"status":"bogus"}`, wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "invalid priority", body: `{"priority":"urgent"}`, wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "title too long", body: `{"title":"` + strings.Repeat("a", 201) + `"}`, wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "malformed json", body: `{"title":`, wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "empty body", body: ``, wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "invalid due_date", body: `{"due_date":"tomorrow"}`, wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "unknown task", useID: "missing", body: `{"title":"x"}`, wantStatus: http.StatusNotFound, wantCode: "NOT_FOUND"},
		{name: "unknown task is reported before invalid status", useID: "missing", body: `{"status":"bogus"}`, wantStatus: http.StatusNotFound, wantCode: "NOT_FOUND"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRouter()
			id := tt.useID
			if id == "" {
				id = taskIDByTitle(t, r, seedTitle1)
			}
			w := do(r, http.MethodPut, "/api/v1/tasks/"+id, tt.body)
			if tt.wantStatus != http.StatusOK {
				requireError(t, w, tt.wantStatus, tt.wantCode)
				return
			}
			require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
			task := decodeBody[models.Task](t, w)
			assert.Equal(t, id, task.ID)
			if tt.check != nil {
				tt.check(t, task)
			}
		})
	}
}

func TestCharacterization_UpdateTask_NotFoundMessage(t *testing.T) {
	r := newRouter()
	w := do(r, http.MethodPut, "/api/v1/tasks/missing", `{"title":"x"}`)
	e := requireError(t, w, http.StatusNotFound, "NOT_FOUND")
	assert.Equal(t, "task with ID missing not found", e.Error.Message)
}

func TestCharacterization_UpdateTask_CompletedAtNotClearedWhenReopened(t *testing.T) {
	r := newRouter()
	id := taskIDByTitle(t, r, seedTitle1)
	require.Equal(t, http.StatusOK, do(r, http.MethodPut, "/api/v1/tasks/"+id, `{"status":"completed"}`).Code)
	w := do(r, http.MethodPut, "/api/v1/tasks/"+id, `{"status":"pending"}`)
	require.Equal(t, http.StatusOK, w.Code)
	task := decodeBody[models.Task](t, w)
	assert.Equal(t, models.TaskStatusPending, task.Status)
	assert.NotNil(t, task.CompletedAt, "completed_at is currently never cleared")
}

func TestCharacterization_UpdateTask_PartialApplicationOnValidationFailure(t *testing.T) {
	// Quirk pinned on purpose: fields applied before the failing one are kept
	// even though the request returns 400.
	r := newRouter()
	id := taskIDByTitle(t, r, seedTitle1)
	w := do(r, http.MethodPut, "/api/v1/tasks/"+id, `{"title":"Changed","priority":"urgent"}`)
	e := requireError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
	assert.Equal(t, "invalid priority: urgent", e.Error.Message)

	got := decodeBody[models.Task](t, do(r, http.MethodGet, "/api/v1/tasks/"+id, ""))
	assert.Equal(t, "Changed", got.Title)
	assert.Equal(t, models.TaskPriorityHigh, got.Priority)
}

// ---------------------------------------------------------------------------
// update task status (PATCH)
// ---------------------------------------------------------------------------

func TestCharacterization_UpdateTaskStatus(t *testing.T) {
	validStatuses := []models.TaskStatus{
		models.TaskStatusPending, models.TaskStatusInProgress, models.TaskStatusCompleted,
		models.TaskStatusCancelled, models.TaskStatusOnHold,
	}
	for _, status := range validStatuses {
		t.Run("valid status "+string(status), func(t *testing.T) {
			r := newRouter()
			id := taskIDByTitle(t, r, seedTitle1)
			w := do(r, http.MethodPatch, "/api/v1/tasks/"+id+"/status", fmt.Sprintf(`{"status":%q}`, string(status)))
			require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
			task := decodeBody[models.Task](t, w)
			assert.Equal(t, status, task.Status)
			if status == models.TaskStatusCompleted {
				assert.NotNil(t, task.CompletedAt)
			} else {
				assert.Nil(t, task.CompletedAt)
			}
		})
	}

	errTests := []struct {
		name        string
		useID       string
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{"invalid status", "", `{"status":"bogus"}`, http.StatusBadRequest, "VALIDATION_ERROR", "invalid status: bogus"},
		{"status is case sensitive", "", `{"status":"Completed"}`, http.StatusBadRequest, "VALIDATION_ERROR", "invalid status: Completed"},
		{"missing status", "", `{}`, http.StatusBadRequest, "VALIDATION_ERROR", ""},
		{"empty status", "", `{"status":""}`, http.StatusBadRequest, "VALIDATION_ERROR", ""},
		{"malformed json", "", `{"status":`, http.StatusBadRequest, "VALIDATION_ERROR", ""},
		{"empty body", "", ``, http.StatusBadRequest, "VALIDATION_ERROR", ""},
		{"unknown task", "missing", `{"status":"completed"}`, http.StatusNotFound, "NOT_FOUND", "task with ID missing not found"},
		{"invalid status wins over unknown task", "missing", `{"status":"bogus"}`, http.StatusBadRequest, "VALIDATION_ERROR", "invalid status: bogus"},
	}
	for _, tt := range errTests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRouter()
			id := tt.useID
			if id == "" {
				id = taskIDByTitle(t, r, seedTitle1)
			}
			w := do(r, http.MethodPatch, "/api/v1/tasks/"+id+"/status", tt.body)
			e := requireError(t, w, tt.wantStatus, tt.wantCode)
			if tt.wantMessage != "" {
				assert.Equal(t, tt.wantMessage, e.Error.Message)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// delete task
// ---------------------------------------------------------------------------

func TestCharacterization_DeleteTask(t *testing.T) {
	t.Run("delete then get returns 404", func(t *testing.T) {
		r := newRouter()
		id := taskIDByTitle(t, r, seedTitle1)

		w := do(r, http.MethodDelete, "/api/v1/tasks/"+id, "")
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Empty(t, w.Body.String())

		requireError(t, do(r, http.MethodGet, "/api/v1/tasks/"+id, ""), http.StatusNotFound, "NOT_FOUND")
		assert.Equal(t, 1, listTasks(t, r, "").TotalCount)
	})

	t.Run("second delete returns 404", func(t *testing.T) {
		r := newRouter()
		id := taskIDByTitle(t, r, seedTitle1)
		require.Equal(t, http.StatusNoContent, do(r, http.MethodDelete, "/api/v1/tasks/"+id, "").Code)
		e := requireError(t, do(r, http.MethodDelete, "/api/v1/tasks/"+id, ""), http.StatusNotFound, "NOT_FOUND")
		assert.Equal(t, "task with ID "+id+" not found", e.Error.Message)
	})

	t.Run("unknown id returns 404", func(t *testing.T) {
		r := newRouter()
		requireError(t, do(r, http.MethodDelete, "/api/v1/tasks/missing", ""), http.StatusNotFound, "NOT_FOUND")
	})

	t.Run("comments of a deleted task return 404", func(t *testing.T) {
		r := newRouter()
		id := taskIDByTitle(t, r, seedTitle1)
		require.Equal(t, http.StatusNoContent, do(r, http.MethodDelete, "/api/v1/tasks/"+id, "").Code)
		requireError(t, do(r, http.MethodGet, "/api/v1/tasks/"+id+"/comments", ""), http.StatusNotFound, "NOT_FOUND")
	})
}

// ---------------------------------------------------------------------------
// comments
// ---------------------------------------------------------------------------

func TestCharacterization_Comments_Lifecycle(t *testing.T) {
	r := newRouter()
	taskID := taskIDByTitle(t, r, seedTitle1)
	base := "/api/v1/tasks/" + taskID + "/comments"

	// initially empty, serialized as [] not null
	w := do(r, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"comments":[],"total":0}`, w.Body.String())

	// add
	w = do(r, http.MethodPost, base, `{"author":"alice","body":"first"}`)
	require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())
	c1 := decodeBody[models.Comment](t, w)
	assert.NotEmpty(t, c1.ID)
	assert.Equal(t, taskID, c1.TaskID)
	assert.Equal(t, "alice", c1.Author)
	assert.Equal(t, "first", c1.Body)
	assert.False(t, c1.CreatedAt.IsZero())
	assert.False(t, c1.UpdatedAt.IsZero())

	w = do(r, http.MethodPost, base, `{"author":"bob","body":"second"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	c2 := decodeBody[models.Comment](t, w)
	assert.NotEqual(t, c1.ID, c2.ID)

	// list (assert as a set: order relies on timestamps and is not asserted)
	w = do(r, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, w.Code)
	list := decodeBody[models.ListCommentsResponse](t, w)
	assert.Equal(t, 2, list.Total)
	ids := []string{}
	for _, c := range list.Comments {
		ids = append(ids, c.ID)
	}
	assert.ElementsMatch(t, []string{c1.ID, c2.ID}, ids)

	// comments are scoped to their task
	otherID := taskIDByTitle(t, r, seedTitle2)
	other := decodeBody[models.ListCommentsResponse](t, do(r, http.MethodGet, "/api/v1/tasks/"+otherID+"/comments", ""))
	assert.Equal(t, 0, other.Total)

	// delete
	w = do(r, http.MethodDelete, base+"/"+c1.ID, "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())

	list = decodeBody[models.ListCommentsResponse](t, do(r, http.MethodGet, base, ""))
	assert.Equal(t, 1, list.Total)
	require.Len(t, list.Comments, 1)
	assert.Equal(t, c2.ID, list.Comments[0].ID)

	// deleting again is a 404 with a descriptive message
	w = do(r, http.MethodDelete, base+"/"+c1.ID, "")
	e := requireError(t, w, http.StatusNotFound, "NOT_FOUND")
	assert.Equal(t, fmt.Sprintf("comment with ID %s not found on task %s", c1.ID, taskID), e.Error.Message)
}

func TestCharacterization_Comments_UnknownTaskReturns404(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"list", http.MethodGet, "/api/v1/tasks/missing/comments", ""},
		{"add", http.MethodPost, "/api/v1/tasks/missing/comments", `{"author":"a","body":"b"}`},
		{"delete", http.MethodDelete, "/api/v1/tasks/missing/comments/abc", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRouter()
			e := requireError(t, do(r, tt.method, tt.path, tt.body), http.StatusNotFound, "NOT_FOUND")
			assert.Equal(t, "task with ID missing not found", e.Error.Message)
		})
	}
}

func TestCharacterization_Comments_AddValidation(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"empty body", ``, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"malformed json", `{"author":`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"missing author", `{"body":"hello"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"missing body", `{"author":"alice"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"empty author", `{"author":"","body":"hello"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"empty body text", `{"author":"alice","body":""}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"author too long", `{"author":"` + strings.Repeat("a", 101) + `","body":"hello"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"body too long", `{"author":"alice","body":"` + strings.Repeat("b", 5001) + `"}`, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"author at max length", `{"author":"` + strings.Repeat("a", 100) + `","body":"hello"}`, http.StatusCreated, ""},
		{"body at max length", `{"author":"alice","body":"` + strings.Repeat("b", 5000) + `"}`, http.StatusCreated, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRouter()
			taskID := taskIDByTitle(t, r, seedTitle1)
			base := "/api/v1/tasks/" + taskID + "/comments"
			w := do(r, http.MethodPost, base, tt.body)
			if tt.wantStatus == http.StatusCreated {
				require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())
				return
			}
			requireError(t, w, tt.wantStatus, tt.wantCode)
			list := decodeBody[models.ListCommentsResponse](t, do(r, http.MethodGet, base, ""))
			assert.Equal(t, 0, list.Total, "no comment is stored on failure")
		})
	}
}
