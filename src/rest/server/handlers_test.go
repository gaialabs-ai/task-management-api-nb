package server_test

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Characterization tests: current behavior of every endpoint.
// ---------------------------------------------------------------------------

func TestListTasks(t *testing.T) {
	router := newTestRouter(t)

	rec := do(t, router, http.MethodGet, "/api/v1/tasks", "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	assert.EqualValues(t, 2, body["total_count"])
	assert.Len(t, body["tasks"], 2)
	assert.NotContains(t, body, "next_page_token")
}

func TestListTasksFiltersSortAndPaging(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantTotal float64
		wantTasks int
		wantNext  string
	}{
		{name: "status pending", query: "?status=pending", wantTotal: 2, wantTasks: 2},
		{name: "status completed has none", query: "?status=completed", wantTotal: 0, wantTasks: 0},
		{name: "tag filter", query: "?tags=grpc", wantTotal: 1, wantTasks: 1},
		{name: "unknown tag", query: "?tags=nope", wantTotal: 0, wantTasks: 0},
		{name: "assigned_to filter without matches", query: "?assigned_to=nobody", wantTotal: 0, wantTasks: 0},
		{name: "page size", query: "?page_size=1", wantTotal: 2, wantTasks: 1, wantNext: "1"},
		{name: "sort order", query: "?sort_order=priority_desc", wantTotal: 2, wantTasks: 2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			router := newTestRouter(t)
			rec := do(t, router, http.MethodGet, "/api/v1/tasks"+tc.query, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			body := decodeMap(t, rec)
			assert.Equal(t, tc.wantTotal, body["total_count"])
			tasks, _ := body["tasks"].([]any)
			assert.Len(t, tasks, tc.wantTasks)
			if tc.wantNext != "" {
				assert.Equal(t, tc.wantNext, body["next_page_token"])
			}
		})
	}
}

func TestListTasksSortPriorityDescPutsHighFirst(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/api/v1/tasks?sort_order=priority_desc", "")
	require.Equal(t, http.StatusOK, rec.Code)
	tasks := decodeMap(t, rec)["tasks"].([]any)
	require.Len(t, tasks, 2)
	assert.Equal(t, "high", tasks[0].(map[string]any)["priority"])
	assert.Equal(t, "medium", tasks[1].(map[string]any)["priority"])
}

func TestSearchTasks(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantTotal float64
	}{
		{name: "matches one", query: "?q=rest", wantTotal: 1},
		{name: "case insensitive", query: "?q=GRPC", wantTotal: 1},
		{name: "matches both", query: "?q=go", wantTotal: 2},
		{name: "no match", query: "?q=zzzz", wantTotal: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			router := newTestRouter(t)
			rec := do(t, router, http.MethodGet, "/api/v1/tasks/search"+tc.query, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			body := decodeMap(t, rec)
			assert.Equal(t, tc.wantTotal, body["total_count"])
			assert.Contains(t, body, "query")
			assert.Contains(t, body, "tasks")
		})
	}
}

func TestSearchTasksRequiresQuery(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/api/v1/tasks/search", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	inner := errorEnvelope(t, rec)
	assert.Equal(t, "VALIDATION_ERROR", inner["code"])
	assert.Equal(t, "Query parameter 'q' is required", inner["message"])
	assert.Equal(t, []string{"q"}, detailFields(t, inner))
}

func TestGetTaskStats(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/api/v1/tasks/stats", "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	assert.EqualValues(t, 2, body["total"])

	byStatus := body["by_status"].(map[string]any)
	assert.EqualValues(t, 2, byStatus["pending"])
	for _, k := range []string{"in_progress", "completed", "cancelled", "on_hold"} {
		assert.EqualValues(t, 0, byStatus[k], k)
	}

	byPriority := body["by_priority"].(map[string]any)
	assert.EqualValues(t, 1, byPriority["high"])
	assert.EqualValues(t, 1, byPriority["medium"])
	assert.EqualValues(t, 0, byPriority["low"])
	assert.EqualValues(t, 0, byPriority["critical"])
}

func TestGetTask(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)

	rec := do(t, router, http.MethodGet, "/api/v1/tasks/"+id, "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	assert.Equal(t, id, body["id"])
	assert.Equal(t, "pending", body["status"])
	assert.Equal(t, "system", body["created_by"])
}

func TestGetTaskNotFound(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/api/v1/tasks/"+unknownUUID, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	inner := errorEnvelope(t, rec)
	assert.Equal(t, "NOT_FOUND", inner["code"])
	assert.Equal(t, "task with ID "+unknownUUID+" not found", inner["message"])
	assert.Empty(t, inner["details"])
}

func TestCreateTask(t *testing.T) {
	router := newTestRouter(t)

	rec := do(t, router, http.MethodPost, "/api/v1/tasks", `{"title":"Learn Go","description":"tutorial","priority":"high","tags":["a","b"]}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	body := decodeMap(t, rec)
	id := body["id"].(string)
	assert.Equal(t, "/api/v1/tasks/"+id, rec.Header().Get("Location"))
	assert.Equal(t, "Learn Go", body["title"])
	assert.Equal(t, "pending", body["status"])
	assert.Equal(t, "high", body["priority"])
	assert.Equal(t, []any{"a", "b"}, body["tags"])

	// Visible via GET afterwards.
	rec = do(t, router, http.MethodGet, "/api/v1/tasks/"+id, "")
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestCreateTaskDefaults(t *testing.T) {
	router := newTestRouter(t)
	body := createTask(t, router, `{"title":"Minimal"}`)
	assert.Equal(t, "medium", body["priority"])
	assert.Equal(t, []any{}, body["tags"])
}

func TestUpdateTask(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)

	rec := do(t, router, http.MethodPut, "/api/v1/tasks/"+id, `{"title":"Renamed","status":"completed","priority":"critical"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := decodeMap(t, rec)
	assert.Equal(t, "Renamed", body["title"])
	assert.Equal(t, "completed", body["status"])
	assert.Equal(t, "critical", body["priority"])
	assert.Contains(t, body, "completed_at")
}

func TestUpdateTaskNotFound(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodPut, "/api/v1/tasks/"+unknownUUID, `{"title":"x"}`)
	require.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "NOT_FOUND", errorEnvelope(t, rec)["code"])
}

func TestUpdateTaskStatus(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)

	rec := do(t, router, http.MethodPatch, "/api/v1/tasks/"+id+"/status", `{"status":"in_progress"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "in_progress", decodeMap(t, rec)["status"])
}

func TestUpdateTaskStatusNotFound(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodPatch, "/api/v1/tasks/"+unknownUUID+"/status", `{"status":"completed"}`)
	require.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "NOT_FOUND", errorEnvelope(t, rec)["code"])
}

func TestDeleteTask(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)

	rec := do(t, router, http.MethodDelete, "/api/v1/tasks/"+id, "")
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, rec.Body.String())

	rec = do(t, router, http.MethodGet, "/api/v1/tasks/"+id, "")
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = do(t, router, http.MethodDelete, "/api/v1/tasks/"+id, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "NOT_FOUND", errorEnvelope(t, rec)["code"])
}

func TestComments(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)
	base := "/api/v1/tasks/" + id + "/comments"

	// Empty list.
	rec := do(t, router, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	assert.EqualValues(t, 0, body["total"])
	assert.Equal(t, []any{}, body["comments"])

	// Add.
	rec = do(t, router, http.MethodPost, base, `{"author":"alice","body":"hello"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	comment := decodeMap(t, rec)
	commentID := comment["id"].(string)
	assert.Equal(t, id, comment["task_id"])
	assert.Equal(t, "alice", comment["author"])
	assert.Equal(t, "hello", comment["body"])

	// List contains it.
	rec = do(t, router, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.EqualValues(t, 1, decodeMap(t, rec)["total"])

	// Delete.
	rec = do(t, router, http.MethodDelete, base+"/"+commentID, "")
	assert.Equal(t, http.StatusNoContent, rec.Code)

	// Delete again -> 404 with the legacy message.
	rec = do(t, router, http.MethodDelete, base+"/"+commentID, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	inner := errorEnvelope(t, rec)
	assert.Equal(t, "NOT_FOUND", inner["code"])
	assert.Equal(t, "comment with ID "+commentID+" not found on task "+id, inner["message"])
}

func TestCommentsOnUnknownTask(t *testing.T) {
	router := newTestRouter(t)
	base := "/api/v1/tasks/" + unknownUUID + "/comments"

	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "list", method: http.MethodGet, path: base},
		{name: "add", method: http.MethodPost, path: base, body: `{"author":"a","body":"b"}`},
		{name: "delete", method: http.MethodDelete, path: base + "/" + unknownUUID},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, router, tc.method, tc.path, tc.body)
			require.Equal(t, http.StatusNotFound, rec.Code)
			inner := errorEnvelope(t, rec)
			assert.Equal(t, "NOT_FOUND", inner["code"])
			assert.Equal(t, "task with ID "+unknownUUID+" not found", inner["message"])
		})
	}
}

func TestHealthStillWorks(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/health", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "healthy", decodeMap(t, rec)["status"])
}

// ---------------------------------------------------------------------------
// Validation and error envelope behavior.
// ---------------------------------------------------------------------------

func TestValidationErrors(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)
	longTitle := make([]byte, 201)
	for i := range longTitle {
		longTitle[i] = 'a'
	}

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantCode   string
		wantFields []string
	}{
		{name: "invalid status filter", method: http.MethodGet, path: "/api/v1/tasks?status=bogus", wantCode: "VALIDATION_ERROR", wantFields: []string{"status"}},
		{name: "invalid sort_order", method: http.MethodGet, path: "/api/v1/tasks?sort_order=sideways", wantCode: "VALIDATION_ERROR", wantFields: []string{"sort_order"}},
		{name: "invalid status and sort_order", method: http.MethodGet, path: "/api/v1/tasks?status=x&sort_order=y", wantCode: "VALIDATION_ERROR", wantFields: []string{"status", "sort_order"}},
		{name: "create missing title", method: http.MethodPost, path: "/api/v1/tasks", body: `{}`, wantCode: "VALIDATION_ERROR", wantFields: []string{"title"}},
		{name: "create title too long", method: http.MethodPost, path: "/api/v1/tasks", body: `{"title":"` + string(longTitle) + `"}`, wantCode: "VALIDATION_ERROR", wantFields: []string{"title"}},
		{name: "create invalid priority", method: http.MethodPost, path: "/api/v1/tasks", body: `{"title":"x","priority":"urgent"}`, wantCode: "VALIDATION_ERROR", wantFields: []string{"priority"}},
		{name: "update invalid status", method: http.MethodPut, path: "/api/v1/tasks/" + id, body: `{"status":"bogus"}`, wantCode: "VALIDATION_ERROR", wantFields: []string{"status"}},
		{name: "update invalid priority", method: http.MethodPut, path: "/api/v1/tasks/" + id, body: `{"priority":"urgent"}`, wantCode: "VALIDATION_ERROR", wantFields: []string{"priority"}},
		{name: "patch invalid status", method: http.MethodPatch, path: "/api/v1/tasks/" + id + "/status", body: `{"status":"bogus"}`, wantCode: "VALIDATION_ERROR", wantFields: []string{"status"}},
		{name: "patch missing status", method: http.MethodPatch, path: "/api/v1/tasks/" + id + "/status", body: `{}`, wantCode: "VALIDATION_ERROR", wantFields: []string{"status"}},
		{name: "comment missing fields", method: http.MethodPost, path: "/api/v1/tasks/" + id + "/comments", body: `{}`, wantCode: "VALIDATION_ERROR", wantFields: []string{"author", "body"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, router, tc.method, tc.path, tc.body)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			inner := errorEnvelope(t, rec)
			assert.Equal(t, tc.wantCode, inner["code"])
			assert.Equal(t, tc.wantFields, detailFields(t, inner))
		})
	}
}

func TestEnumErrorDetailsMessage(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/api/v1/tasks?status=bogus", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	details := errorEnvelope(t, rec)["details"].([]any)
	require.Len(t, details, 1)
	detail := details[0].(map[string]any)
	assert.Equal(t, "status", detail["field"])
	assert.Equal(t, "must be one of: pending, in_progress, completed, cancelled, on_hold", detail["message"])
}

func TestInvalidPathUUIDs(t *testing.T) {
	router := newTestRouter(t)

	tests := []struct {
		name      string
		method    string
		path      string
		body      string
		wantField string
	}{
		{name: "get", method: http.MethodGet, path: "/api/v1/tasks/not-a-uuid", wantField: "id"},
		{name: "put", method: http.MethodPut, path: "/api/v1/tasks/not-a-uuid", body: `{"title":"x"}`, wantField: "id"},
		{name: "patch status", method: http.MethodPatch, path: "/api/v1/tasks/123/status", body: `{"status":"pending"}`, wantField: "id"},
		{name: "delete", method: http.MethodDelete, path: "/api/v1/tasks/not-a-uuid", wantField: "id"},
		{name: "list comments", method: http.MethodGet, path: "/api/v1/tasks/not-a-uuid/comments", wantField: "id"},
		{name: "add comment", method: http.MethodPost, path: "/api/v1/tasks/not-a-uuid/comments", body: `{"author":"a","body":"b"}`, wantField: "id"},
		{name: "delete comment bad task id", method: http.MethodDelete, path: "/api/v1/tasks/not-a-uuid/comments/" + unknownUUID, wantField: "id"},
		{name: "delete comment bad comment id", method: http.MethodDelete, path: "/api/v1/tasks/" + unknownUUID + "/comments/nope", wantField: "commentId"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, router, tc.method, tc.path, tc.body)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			inner := errorEnvelope(t, rec)
			assert.Equal(t, "VALIDATION_ERROR", inner["code"])
			assert.Equal(t, []string{tc.wantField}, detailFields(t, inner))
		})
	}
}

func TestMalformedJSON(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantFields []string
	}{
		{name: "syntax error", method: http.MethodPost, path: "/api/v1/tasks", body: `{bad json`, wantFields: []string{}},
		{name: "truncated", method: http.MethodPost, path: "/api/v1/tasks", body: `{"title":"x"`, wantFields: []string{}},
		{name: "empty body", method: http.MethodPost, path: "/api/v1/tasks", body: ``, wantFields: []string{}},
		{name: "array instead of object", method: http.MethodPost, path: "/api/v1/tasks", body: `[]`, wantFields: []string{}},
		{name: "wrong type title", method: http.MethodPost, path: "/api/v1/tasks", body: `{"title":123}`, wantFields: []string{"title"}},
		{name: "wrong type tags", method: http.MethodPost, path: "/api/v1/tasks", body: `{"title":"x","tags":"nope"}`, wantFields: []string{"tags"}},
		{name: "put empty body", method: http.MethodPut, path: "/api/v1/tasks/" + id, body: ``, wantFields: []string{}},
		{name: "patch syntax error", method: http.MethodPatch, path: "/api/v1/tasks/" + id + "/status", body: `{`, wantFields: []string{}},
		{name: "comment wrong type", method: http.MethodPost, path: "/api/v1/tasks/" + id + "/comments", body: `{"author":1,"body":"x"}`, wantFields: []string{"author"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, router, tc.method, tc.path, tc.body)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			inner := errorEnvelope(t, rec)
			assert.Equal(t, "INVALID_JSON", inner["code"])
			assert.Equal(t, tc.wantFields, detailFields(t, inner))
		})
	}
}

func TestNoRoute(t *testing.T) {
	router := newTestRouter(t)

	for _, path := range []string{"/nope", "/api/v1/unknown", "/api/v2/tasks"} {
		t.Run(path, func(t *testing.T) {
			rec := do(t, router, http.MethodGet, path, "")
			require.Equal(t, http.StatusNotFound, rec.Code)
			assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")
			assert.Equal(t, "NOT_FOUND", errorEnvelope(t, rec)["code"])
		})
	}
}

func TestNoMethod(t *testing.T) {
	router := newTestRouter(t)

	tests := []struct {
		method string
		path   string
	}{
		{method: http.MethodDelete, path: "/api/v1/tasks"},
		{method: http.MethodPost, path: "/health"},
		{method: http.MethodPatch, path: "/api/v1/tasks"},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := do(t, router, tc.method, tc.path, "")
			require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
			assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")
			assert.Equal(t, "METHOD_NOT_ALLOWED", errorEnvelope(t, rec)["code"])
		})
	}
}

func TestPanicRecovery(t *testing.T) {
	router := newTestRouter(t)
	router.GET("/boom", func(c *gin.Context) {
		panic("super secret internal detail")
	})

	rec := do(t, router, http.MethodGet, "/boom", "")
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	inner := errorEnvelope(t, rec)
	assert.Equal(t, "INTERNAL_ERROR", inner["code"])
	assert.NotContains(t, rec.Body.String(), "super secret")

	// The server keeps serving after a panic.
	rec = do(t, router, http.MethodGet, "/health", "")
	assert.Equal(t, http.StatusOK, rec.Code)
}

// TestHealthCharacterization pins the shape of /health as it was before the
// health package replaced it.
func TestHealthCharacterization(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/health", "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	for _, key := range []string{"status", "timestamp", "service", "version", "process"} {
		assert.Contains(t, body, key)
	}
	assert.Equal(t, "task-api-go", body["service"])
	process, ok := body["process"].(map[string]any)
	require.True(t, ok)
	for _, key := range []string{"owner", "hostname", "pid", "uptime", "go_version"} {
		assert.Contains(t, process, key)
	}
}
