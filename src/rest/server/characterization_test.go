package server_test

// Characterization tests: these pin the CURRENT behavior of all REST routes,
// quirks included. They intentionally document, not judge, the behavior.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/testutil"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	seedTitle1 = "Implement Go REST API"
	seedTitle2 = "Add gRPC support"
	missingID  = "00000000-0000-0000-0000-000000000000"
)

type resp struct {
	*httptest.ResponseRecorder
}

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &m), "body: %s", r.Body.String())
	return m
}

func do(r *gin.Engine, method, path string, body any, headers ...string) resp {
	var rd *bytes.Reader
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case string:
		rd = bytes.NewReader([]byte(b))
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return resp{w}
}

// assertError checks status and the {error:{code,message}} body shape.
func assertError(t *testing.T, r resp, status int, code string) map[string]any {
	t.Helper()
	require.Equal(t, status, r.Code, "body: %s", r.Body.String())
	assert.Contains(t, r.Header().Get("Content-Type"), "application/json")
	body := r.json(t)
	require.Len(t, body, 1)
	e, ok := body["error"].(map[string]any)
	require.True(t, ok, "error must be an object")
	assert.Equal(t, code, e["code"])
	assert.NotEmpty(t, e["message"])
	assert.NotContains(t, e, "details")
	return e
}

func tasksOf(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, ok := body["tasks"].([]any)
	require.True(t, ok, "tasks must be an array, got %#v", body["tasks"])
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

func titles(ts []map[string]any) []string {
	out := make([]string, len(ts))
	for i, v := range ts {
		out[i], _ = v["title"].(string)
	}
	return out
}

func createTask(t *testing.T, r *gin.Engine, body any) map[string]any {
	t.Helper()
	w := do(r, http.MethodPost, "/api/v1/tasks", body)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	return w.json(t)
}

func seedID(t *testing.T, r *gin.Engine, title string) string {
	t.Helper()
	w := do(r, http.MethodGet, "/api/v1/tasks/search?q="+strings.ReplaceAll(title, " ", "%20"), nil)
	require.Equal(t, http.StatusOK, w.Code)
	for _, tk := range tasksOf(t, w.json(t)) {
		if tk["title"] == title {
			return tk["id"].(string)
		}
	}
	t.Fatalf("seed task %q not found", title)
	return ""
}

// ---------------------------------------------------------------- health

func TestHealth(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	w := do(r, http.MethodGet, "/health", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
	b := w.json(t)
	assert.Equal(t, "healthy", b["status"])
	assert.Equal(t, "task-api-go", b["service"])
	assert.Equal(t, "1.1.0", b["version"])
	assert.NotEmpty(t, b["timestamp"])
	p, ok := b["process"].(map[string]any)
	require.True(t, ok)
	for _, k := range []string{"owner", "hostname", "pid", "uptime", "go_version"} {
		assert.Contains(t, p, k)
	}
	assert.IsType(t, float64(0), p["pid"])
	assert.True(t, strings.HasPrefix(p["go_version"].(string), "go"))
	assert.Len(t, b, 5)
	assert.Len(t, p, 5)
}

// ------------------------------------------------------------- list tasks

func TestListTasks_Seed(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	w := do(r, http.MethodGet, "/api/v1/tasks", nil)
	require.Equal(t, http.StatusOK, w.Code)
	b := w.json(t)
	assert.EqualValues(t, 2, b["total_count"])
	assert.NotContains(t, b, "next_page_token", "omitted when no further page")
	ts := tasksOf(t, b)
	assert.ElementsMatch(t, []string{seedTitle1, seedTitle2}, titles(ts))
	for _, tk := range ts {
		assert.NotEmpty(t, tk["id"])
		assert.Equal(t, "pending", tk["status"])
		assert.Equal(t, "system", tk["created_by"])
		assert.NotEmpty(t, tk["created_at"])
		assert.NotEmpty(t, tk["updated_at"])
		assert.NotContains(t, tk, "assigned_to")
		assert.NotContains(t, tk, "due_date")
		assert.NotContains(t, tk, "completed_at")
		if tk["title"] == seedTitle1 {
			assert.Equal(t, "high", tk["priority"])
			assert.Equal(t, "Create REST API with Gin framework", tk["description"])
			assert.Equal(t, []any{"go", "rest", "api"}, tk["tags"])
		} else {
			assert.Equal(t, "medium", tk["priority"])
			assert.Equal(t, []any{"go", "grpc", "protobuf"}, tk["tags"])
		}
	}
}

func TestListTasks_Params(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	// Extra tasks with deterministic attributes.
	createTask(t, r, map[string]any{"title": "A-low", "priority": "low", "tags": []string{"x", "y"},
		"assigned_to": "alice", "due_date": "2030-01-02T00:00:00Z"})
	createTask(t, r, map[string]any{"title": "B-critical", "priority": "critical", "tags": []string{"x"},
		"assigned_to": "bob", "due_date": "2030-01-01T00:00:00Z"})
	idC := createTask(t, r, map[string]any{"title": "C-nodue", "priority": "medium"})["id"].(string)
	do(r, http.MethodPatch, "/api/v1/tasks/"+idC+"/status", map[string]any{"status": "in_progress"})

	tests := []struct {
		name      string
		query     string
		wantTotal int
		wantTitle []string // exact order when ordered
		ordered   bool
		wantNext  string
	}{
		{name: "default", query: "", wantTotal: 5},
		{name: "status filter", query: "?status=in_progress", wantTotal: 1, wantTitle: []string{"C-nodue"}, ordered: true},
		{name: "status filter no match", query: "?status=completed", wantTotal: 0, wantTitle: []string{}, ordered: true},
		{name: "unknown status filter yields none", query: "?status=bogus", wantTotal: 0, wantTitle: []string{}, ordered: true},
		{name: "assigned_to filter", query: "?assigned_to=alice", wantTotal: 1, wantTitle: []string{"A-low"}, ordered: true},
		{name: "tags single", query: "?tags=y", wantTotal: 1, wantTitle: []string{"A-low"}, ordered: true},
		{name: "tags AND semantics", query: "?tags=x,y", wantTotal: 1, wantTitle: []string{"A-low"}, ordered: true},
		{name: "tags trimmed spaces", query: "?tags=x,%20y", wantTotal: 1, wantTitle: []string{"A-low"}, ordered: true},
		{name: "tags are case sensitive", query: "?tags=X", wantTotal: 0, wantTitle: []string{}, ordered: true},
		{name: "tags seed", query: "?tags=go", wantTotal: 2},
		{name: "priority_desc", query: "?sort_order=priority_desc&status=pending&tags=x", wantTotal: 2,
			wantTitle: []string{"B-critical", "A-low"}, ordered: true},
		{name: "priority_asc", query: "?sort_order=priority_asc&tags=x", wantTotal: 2,
			wantTitle: []string{"A-low", "B-critical"}, ordered: true},
		{name: "due_date_asc", query: "?sort_order=due_date_asc&tags=x", wantTotal: 2,
			wantTitle: []string{"B-critical", "A-low"}, ordered: true},
		{name: "due_date_desc", query: "?sort_order=due_date_desc&tags=x", wantTotal: 2,
			wantTitle: []string{"A-low", "B-critical"}, ordered: true},
		{name: "created_at_asc", query: "?sort_order=created_at_asc&assigned_to=bob", wantTotal: 1,
			wantTitle: []string{"B-critical"}, ordered: true},
		{name: "unknown sort_order accepted", query: "?sort_order=nonsense", wantTotal: 5},
		{name: "page_size=2 gives next token", query: "?page_size=2", wantTotal: 5, wantNext: "2"},
		{name: "page_size=5 no next token", query: "?page_size=5", wantTotal: 5},
		{name: "page_size=100 ok", query: "?page_size=100", wantTotal: 5},
		{name: "page_token advances", query: "?page_size=2&page_token=2", wantTotal: 5, wantNext: "4"},
		{name: "last page", query: "?page_size=2&page_token=4", wantTotal: 5},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := do(r, http.MethodGet, "/api/v1/tasks"+tc.query, nil)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			b := w.json(t)
			assert.EqualValues(t, tc.wantTotal, b["total_count"])
			if tc.wantNext == "" {
				assert.NotContains(t, b, "next_page_token")
			} else {
				assert.Equal(t, tc.wantNext, b["next_page_token"])
			}
			if tc.wantTotal == 0 {
				// Quirk: no matches serialize "tasks" as null, not [].
				assert.Nil(t, b["tasks"])
				assert.Contains(t, b, "tasks")
				return
			}
			got := titles(tasksOf(t, b))
			if tc.ordered {
				assert.Equal(t, tc.wantTitle, got)
			}
		})
	}

	t.Run("page sizes returned", func(t *testing.T) {
		b := do(r, http.MethodGet, "/api/v1/tasks?page_size=2", nil).json(t)
		assert.Len(t, tasksOf(t, b), 2)
		b = do(r, http.MethodGet, "/api/v1/tasks?page_size=2&page_token=4", nil).json(t)
		assert.Len(t, tasksOf(t, b), 1)
	})

	t.Run("page_token beyond total yields null tasks", func(t *testing.T) {
		b := do(r, http.MethodGet, "/api/v1/tasks?page_token=999", nil).json(t)
		assert.Contains(t, b, "tasks")
		assert.Nil(t, b["tasks"])
		assert.EqualValues(t, 5, b["total_count"])
		assert.NotContains(t, b, "next_page_token")
	})

	t.Run("non-numeric page_token yields 400 (changed by milestone 2; was treated as 0)", func(t *testing.T) {
		assertError(t, do(r, http.MethodGet, "/api/v1/tasks?page_size=2&page_token=abc", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("full pagination walk covers all tasks once", func(t *testing.T) {
		seen := map[string]bool{}
		token := ""
		for i := 0; i < 10; i++ {
			q := "?sort_order=created_at_asc&page_size=2"
			if token != "" {
				q += "&page_token=" + token
			}
			b := do(r, http.MethodGet, "/api/v1/tasks"+q, nil).json(t)
			for _, tk := range tasksOf(t, b) {
				seen[tk["id"].(string)] = true
			}
			nt, _ := b["next_page_token"].(string)
			if nt == "" {
				break
			}
			token = nt
		}
		assert.Len(t, seen, 5)
	})
}

func TestListTasks_Validation(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	for _, q := range []string{"?page_size=0", "?page_size=101", "?page_size=-1", "?page_size=abc"} {
		t.Run(q, func(t *testing.T) {
			assertError(t, do(r, http.MethodGet, "/api/v1/tasks"+q, nil), http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
}

// ----------------------------------------------------------------- search

func TestSearchTasks(t *testing.T) {
	r, _ := testutil.NewRouter(t)

	tests := []struct {
		name      string
		query     string
		wantTotal int
		wantOrder []string
	}{
		// title(3)+desc(2)+tag(1) scoring; seed1 "go" = title 3 + tag 1, seed2 = desc 2 + tag 1
		{"score ordering by relevance", "go", 2, []string{seedTitle1, seedTitle2}},
		{"title+desc+tag best first", "grpc", 1, []string{seedTitle2}},
		{"case-insensitive", "GRPC", 1, []string{seedTitle2}},
		{"description match ranks below title", "implement", 2, []string{seedTitle1, seedTitle2}},
		{"tag-only match", "protobuf", 1, []string{seedTitle2}},
		{"substring match", "ramew", 1, []string{seedTitle1}},
		{"no matches", "zzz-nothing", 0, []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := do(r, http.MethodGet, "/api/v1/tasks/search?q="+tc.query, nil)
			require.Equal(t, http.StatusOK, w.Code)
			b := w.json(t)
			assert.Equal(t, tc.query, b["query"])
			assert.EqualValues(t, tc.wantTotal, b["total_count"])
			// Search returns [] (not null) for empty results.
			assert.Equal(t, tc.wantOrder, titles(tasksOf(t, b)))
		})
	}

	t.Run("page_size limits tasks but not total_count", func(t *testing.T) {
		b := do(r, http.MethodGet, "/api/v1/tasks/search?q=go&page_size=1", nil).json(t)
		assert.EqualValues(t, 2, b["total_count"])
		assert.Equal(t, []string{seedTitle1}, titles(tasksOf(t, b)))
	})

	t.Run("query is echoed url-decoded", func(t *testing.T) {
		b := do(r, http.MethodGet, "/api/v1/tasks/search?q=add%20grpc", nil).json(t)
		assert.Equal(t, "add grpc", b["query"])
		assert.EqualValues(t, 1, b["total_count"])
	})

	for name, q := range map[string]string{
		"missing q":         "",
		"empty q":           "?q=",
		"page_size zero":    "?q=go&page_size=0",
		"page_size too big": "?q=go&page_size=101",
		"page_size not int": "?q=go&page_size=abc",
	} {
		t.Run("400 "+name, func(t *testing.T) {
			e := assertError(t, do(r, http.MethodGet, "/api/v1/tasks/search"+q, nil), http.StatusBadRequest, "VALIDATION_ERROR")
			// Quirk: the message is always the same, even for page_size errors.
			assert.Equal(t, "Query parameter 'q' is required", e["message"])
		})
	}
}

// ------------------------------------------------------------------ stats

func TestStats(t *testing.T) {
	r, _ := testutil.NewRouter(t)

	t.Run("seed", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks/stats", nil)
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"total":2,
			"by_status":{"pending":2,"in_progress":0,"completed":0,"cancelled":0,"on_hold":0},
			"by_priority":{"low":0,"medium":1,"high":1,"critical":0}}`, w.Body.String())
	})

	t.Run("reflects mutations", func(t *testing.T) {
		id := createTask(t, r, map[string]any{"title": "S", "priority": "critical"})["id"].(string)
		do(r, http.MethodPatch, "/api/v1/tasks/"+id+"/status", map[string]any{"status": "on_hold"})
		w := do(r, http.MethodGet, "/api/v1/tasks/stats", nil)
		assert.JSONEq(t, `{"total":3,
			"by_status":{"pending":2,"in_progress":0,"completed":0,"cancelled":0,"on_hold":1},
			"by_priority":{"low":0,"medium":1,"high":1,"critical":1}}`, w.Body.String())

		do(r, http.MethodDelete, "/api/v1/tasks/"+id, nil)
		b := do(r, http.MethodGet, "/api/v1/tasks/stats", nil).json(t)
		assert.EqualValues(t, 2, b["total"])
	})
}

// -------------------------------------------------------------- create task

func TestCreateTask(t *testing.T) {
	r, _ := testutil.NewRouter(t)

	t.Run("minimal applies defaults", func(t *testing.T) {
		w := do(r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "Minimal"})
		require.Equal(t, http.StatusCreated, w.Code)
		b := w.json(t)
		id := b["id"].(string)
		assert.NotEmpty(t, id)
		assert.Equal(t, "/api/v1/tasks/"+id, w.Header().Get("Location"))
		assert.Equal(t, "Minimal", b["title"])
		assert.Equal(t, "", b["description"])
		assert.Equal(t, "pending", b["status"])
		assert.Equal(t, "medium", b["priority"])
		assert.Equal(t, []any{}, b["tags"], "nil tags normalized to []")
		assert.Equal(t, "system", b["created_by"])
		assert.NotEmpty(t, b["created_at"])
		assert.Equal(t, b["created_at"], b["updated_at"])
		for _, k := range []string{"assigned_to", "due_date", "completed_at"} {
			assert.NotContains(t, b, k)
		}

		// retrievable
		g := do(r, http.MethodGet, "/api/v1/tasks/"+id, nil)
		require.Equal(t, http.StatusOK, g.Code)
		assert.Equal(t, b, g.json(t))
	})

	t.Run("full payload", func(t *testing.T) {
		w := do(r, http.MethodPost, "/api/v1/tasks", map[string]any{
			"title": "Full", "description": "d", "priority": "high",
			"tags": []string{"a", "b"}, "assigned_to": "carol", "due_date": "2031-05-06T07:08:09Z",
		})
		require.Equal(t, http.StatusCreated, w.Code)
		b := w.json(t)
		assert.Equal(t, "d", b["description"])
		assert.Equal(t, "high", b["priority"])
		assert.Equal(t, []any{"a", "b"}, b["tags"])
		assert.Equal(t, "carol", b["assigned_to"])
		assert.Equal(t, "2031-05-06T07:08:09Z", b["due_date"])
		assert.Equal(t, "pending", b["status"])
	})

	t.Run("ignores client-supplied status/id/created_by", func(t *testing.T) {
		b := createTask(t, r, map[string]any{"title": "X", "status": "completed", "id": "mine", "created_by": "me"})
		assert.Equal(t, "pending", b["status"])
		assert.NotEqual(t, "mine", b["id"])
		assert.Equal(t, "system", b["created_by"])
	})

	t.Run("title boundary 200 ok", func(t *testing.T) {
		createTask(t, r, map[string]any{"title": strings.Repeat("a", 200)})
	})

	bad := []struct {
		name string
		body any
	}{
		{"missing title", map[string]any{"description": "x"}},
		{"empty title", map[string]any{"title": ""}},
		{"title too long", map[string]any{"title": strings.Repeat("a", 201)}},
		{"malformed json", `{"title": `},
		{"empty body", ""},
		{"wrong type", map[string]any{"title": 5}},
		{"bad due_date", map[string]any{"title": "x", "due_date": "tomorrow"}},
		{"invalid priority", map[string]any{"title": "x", "priority": "urgent"}},
	}
	for _, tc := range bad {
		t.Run("400 "+tc.name, func(t *testing.T) {
			w := do(r, http.MethodPost, "/api/v1/tasks", tc.body)
			assertError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
			assert.Empty(t, w.Header().Get("Location"))
		})
	}

	t.Run("invalid priority message and nothing persisted", func(t *testing.T) {
		before := do(r, http.MethodGet, "/api/v1/tasks", nil).json(t)["total_count"]
		e := assertError(t, do(r, http.MethodPost, "/api/v1/tasks", map[string]any{"title": "x", "priority": "urgent"}),
			http.StatusBadRequest, "VALIDATION_ERROR")
		assert.Equal(t, "invalid priority: urgent", e["message"])
		after := do(r, http.MethodGet, "/api/v1/tasks", nil).json(t)["total_count"]
		assert.Equal(t, before, after)
	})
}

// ---------------------------------------------------------------- get task

func TestGetTask(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	id := seedID(t, r, seedTitle1)

	w := do(r, http.MethodGet, "/api/v1/tasks/"+id, nil)
	require.Equal(t, http.StatusOK, w.Code)
	b := w.json(t)
	assert.Equal(t, id, b["id"])
	assert.Equal(t, seedTitle1, b["title"])

	e := assertError(t, do(r, http.MethodGet, "/api/v1/tasks/"+missingID, nil), http.StatusNotFound, "NOT_FOUND")
	assert.Equal(t, "task with ID "+missingID+" not found", e["message"])

	// Any non-UUID id is simply "not found".
	e = assertError(t, do(r, http.MethodGet, "/api/v1/tasks/not-a-uuid", nil), http.StatusNotFound, "NOT_FOUND")
	assert.Equal(t, "task with ID not-a-uuid not found", e["message"])
}

// ------------------------------------------------------------- update task

func TestUpdateTask(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	id := createTask(t, r, map[string]any{"title": "Orig", "description": "od", "priority": "low", "tags": []string{"t1"}})["id"].(string)
	path := "/api/v1/tasks/" + id

	t.Run("empty object is a no-op 200", func(t *testing.T) {
		before := do(r, http.MethodGet, path, nil).json(t)
		w := do(r, http.MethodPut, path, map[string]any{})
		require.Equal(t, http.StatusOK, w.Code)
		after := w.json(t)
		assert.Equal(t, before["title"], after["title"])
		assert.Equal(t, before["tags"], after["tags"])
		assert.Equal(t, before["created_at"], after["created_at"])
	})

	t.Run("partial update keeps other fields", func(t *testing.T) {
		w := do(r, http.MethodPut, path, map[string]any{"title": "New", "priority": "critical"})
		require.Equal(t, http.StatusOK, w.Code)
		b := w.json(t)
		assert.Equal(t, "New", b["title"])
		assert.Equal(t, "critical", b["priority"])
		assert.Equal(t, "od", b["description"])
		assert.Equal(t, []any{"t1"}, b["tags"])
		assert.Equal(t, "pending", b["status"])
	})

	t.Run("all fields", func(t *testing.T) {
		w := do(r, http.MethodPut, path, map[string]any{
			"title": "T2", "description": "d2", "status": "in_progress", "priority": "high",
			"tags": []string{"p", "q"}, "assigned_to": "dave", "due_date": "2032-01-01T00:00:00Z",
		})
		require.Equal(t, http.StatusOK, w.Code)
		b := w.json(t)
		assert.Equal(t, "T2", b["title"])
		assert.Equal(t, "d2", b["description"])
		assert.Equal(t, "in_progress", b["status"])
		assert.Equal(t, "high", b["priority"])
		assert.Equal(t, []any{"p", "q"}, b["tags"])
		assert.Equal(t, "dave", b["assigned_to"])
		assert.Equal(t, "2032-01-01T00:00:00Z", b["due_date"])
		assert.NotContains(t, b, "completed_at")
	})

	t.Run("empty description and empty tags array are applied", func(t *testing.T) {
		b := do(r, http.MethodPut, path, map[string]any{"description": "", "tags": []string{}}).json(t)
		assert.Equal(t, "", b["description"])
		assert.Equal(t, []any{}, b["tags"])
	})

	t.Run("completing sets completed_at once and keeps it", func(t *testing.T) {
		b := do(r, http.MethodPut, path, map[string]any{"status": "completed"}).json(t)
		assert.Equal(t, "completed", b["status"])
		first := b["completed_at"]
		require.NotEmpty(t, first)
		b = do(r, http.MethodPut, path, map[string]any{"status": "completed"}).json(t)
		assert.Equal(t, first, b["completed_at"])
		// Reopening does not clear completed_at.
		b = do(r, http.MethodPut, path, map[string]any{"status": "pending"}).json(t)
		assert.Equal(t, "pending", b["status"])
		assert.Equal(t, first, b["completed_at"])
	})

	t.Run("invalid status 400 with message", func(t *testing.T) {
		e := assertError(t, do(r, http.MethodPut, path, map[string]any{"status": "bogus"}), http.StatusBadRequest, "VALIDATION_ERROR")
		assert.Equal(t, "invalid status: bogus", e["message"])
	})

	t.Run("invalid priority 400 with message", func(t *testing.T) {
		e := assertError(t, do(r, http.MethodPut, path, map[string]any{"priority": "urgent"}), http.StatusBadRequest, "VALIDATION_ERROR")
		assert.Equal(t, "invalid priority: urgent", e["message"])
	})

	t.Run("quirk: earlier fields persist when a later field is invalid", func(t *testing.T) {
		do(r, http.MethodPut, path, map[string]any{"title": "Before"})
		w := do(r, http.MethodPut, path, map[string]any{"title": "Leaked", "status": "bogus"})
		assertError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
		got := do(r, http.MethodGet, path, nil).json(t)
		assert.Equal(t, "Leaked", got["title"])
	})

	t.Run("binding failures", func(t *testing.T) {
		for name, body := range map[string]any{
			"title too long": map[string]any{"title": strings.Repeat("a", 201)},
			"malformed":      `{`,
			"wrong type":     map[string]any{"title": 1},
			"bad due_date":   map[string]any{"due_date": "nope"},
		} {
			t.Run(name, func(t *testing.T) {
				assertError(t, do(r, http.MethodPut, path, body), http.StatusBadRequest, "VALIDATION_ERROR")
			})
		}
	})

	t.Run("404 for missing task", func(t *testing.T) {
		e := assertError(t, do(r, http.MethodPut, "/api/v1/tasks/"+missingID, map[string]any{"title": "x"}), http.StatusNotFound, "NOT_FOUND")
		assert.Equal(t, "task with ID "+missingID+" not found", e["message"])
	})

	t.Run("body validated before existence (400 beats 404)", func(t *testing.T) {
		assertError(t, do(r, http.MethodPut, "/api/v1/tasks/"+missingID, `{`), http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("missing task with invalid status is 404", func(t *testing.T) {
		assertError(t, do(r, http.MethodPut, "/api/v1/tasks/"+missingID, map[string]any{"status": "bogus"}), http.StatusNotFound, "NOT_FOUND")
	})
}

// ----------------------------------------------------------- status patch

func TestUpdateTaskStatus(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	id := createTask(t, r, map[string]any{"title": "P"})["id"].(string)
	path := "/api/v1/tasks/" + id + "/status"

	for _, s := range []string{"in_progress", "on_hold", "cancelled", "pending"} {
		t.Run("to "+s, func(t *testing.T) {
			w := do(r, http.MethodPatch, path, map[string]any{"status": s})
			require.Equal(t, http.StatusOK, w.Code)
			b := w.json(t)
			assert.Equal(t, s, b["status"])
			assert.Equal(t, id, b["id"])
			assert.NotContains(t, b, "completed_at")
		})
	}

	t.Run("completed sets completed_at", func(t *testing.T) {
		b := do(r, http.MethodPatch, path, map[string]any{"status": "completed"}).json(t)
		assert.Equal(t, "completed", b["status"])
		assert.NotEmpty(t, b["completed_at"])
	})

	t.Run("persisted", func(t *testing.T) {
		assert.Equal(t, "completed", do(r, http.MethodGet, "/api/v1/tasks/"+id, nil).json(t)["status"])
	})

	t.Run("invalid status", func(t *testing.T) {
		e := assertError(t, do(r, http.MethodPatch, path, map[string]any{"status": "bogus"}), http.StatusBadRequest, "VALIDATION_ERROR")
		assert.Equal(t, "invalid status: bogus", e["message"])
	})

	t.Run("missing/empty/malformed", func(t *testing.T) {
		for name, body := range map[string]any{
			"missing field": map[string]any{},
			"empty status":  map[string]any{"status": ""},
			"malformed":     `{`,
			"wrong type":    map[string]any{"status": 3},
		} {
			t.Run(name, func(t *testing.T) {
				assertError(t, do(r, http.MethodPatch, path, body), http.StatusBadRequest, "VALIDATION_ERROR")
			})
		}
	})

	t.Run("404 missing task", func(t *testing.T) {
		e := assertError(t, do(r, http.MethodPatch, "/api/v1/tasks/"+missingID+"/status", map[string]any{"status": "pending"}),
			http.StatusNotFound, "NOT_FOUND")
		assert.Equal(t, "task with ID "+missingID+" not found", e["message"])
	})

	t.Run("invalid status on missing task is 400 (validated first)", func(t *testing.T) {
		assertError(t, do(r, http.MethodPatch, "/api/v1/tasks/"+missingID+"/status", map[string]any{"status": "bogus"}),
			http.StatusBadRequest, "VALIDATION_ERROR")
	})
}

// ------------------------------------------------------------ delete task

func TestDeleteTask(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	id := createTask(t, r, map[string]any{"title": "Del"})["id"].(string)

	w := do(r, http.MethodDelete, "/api/v1/tasks/"+id, nil)
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())

	assertError(t, do(r, http.MethodGet, "/api/v1/tasks/"+id, nil), http.StatusNotFound, "NOT_FOUND")
	e := assertError(t, do(r, http.MethodDelete, "/api/v1/tasks/"+id, nil), http.StatusNotFound, "NOT_FOUND")
	assert.Equal(t, "task with ID "+id+" not found", e["message"])
	assert.EqualValues(t, 2, do(r, http.MethodGet, "/api/v1/tasks", nil).json(t)["total_count"])
}

// --------------------------------------------------------------- comments

func TestComments(t *testing.T) {
	r, _ := testutil.NewRouter(t)
	id := createTask(t, r, map[string]any{"title": "C"})["id"].(string)
	base := "/api/v1/tasks/" + id + "/comments"

	t.Run("empty list is [] with total 0", func(t *testing.T) {
		w := do(r, http.MethodGet, base, nil)
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"comments":[],"total":0}`, w.Body.String())
	})

	var c1, c2 string
	t.Run("add comment", func(t *testing.T) {
		w := do(r, http.MethodPost, base, map[string]any{"author": "ann", "body": "first"})
		require.Equal(t, http.StatusCreated, w.Code)
		b := w.json(t)
		c1 = b["id"].(string)
		assert.NotEmpty(t, c1)
		assert.Equal(t, id, b["task_id"])
		assert.Equal(t, "ann", b["author"])
		assert.Equal(t, "first", b["body"])
		assert.NotEmpty(t, b["created_at"])
		assert.Equal(t, b["created_at"], b["updated_at"])
		assert.Empty(t, w.Header().Get("Location"), "no Location header for comments")

		w = do(r, http.MethodPost, base, map[string]any{"author": "bob", "body": "second"})
		require.Equal(t, http.StatusCreated, w.Code)
		c2 = w.json(t)["id"].(string)
	})

	t.Run("list is ordered by creation time", func(t *testing.T) {
		b := do(r, http.MethodGet, base, nil).json(t)
		assert.EqualValues(t, 2, b["total"])
		cs := b["comments"].([]any)
		require.Len(t, cs, 2)
		assert.Equal(t, c1, cs[0].(map[string]any)["id"])
		assert.Equal(t, c2, cs[1].(map[string]any)["id"])
	})

	t.Run("body boundaries", func(t *testing.T) {
		w := do(r, http.MethodPost, base, map[string]any{"author": strings.Repeat("a", 100), "body": strings.Repeat("b", 5000)})
		assert.Equal(t, http.StatusCreated, w.Code)
	})

	bad := map[string]any{
		"missing author":  map[string]any{"body": "x"},
		"missing body":    map[string]any{"author": "x"},
		"empty author":    map[string]any{"author": "", "body": "x"},
		"empty body":      map[string]any{"author": "x", "body": ""},
		"author too long": map[string]any{"author": strings.Repeat("a", 101), "body": "x"},
		"body too long":   map[string]any{"author": "x", "body": strings.Repeat("b", 5001)},
		"malformed":       `{`,
		"empty request":   "",
	}
	for name, body := range bad {
		t.Run("400 "+name, func(t *testing.T) {
			assertError(t, do(r, http.MethodPost, base, body), http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}

	t.Run("404 on missing task", func(t *testing.T) {
		miss := "/api/v1/tasks/" + missingID + "/comments"
		e := assertError(t, do(r, http.MethodGet, miss, nil), http.StatusNotFound, "NOT_FOUND")
		assert.Equal(t, "task with ID "+missingID+" not found", e["message"])
		assertError(t, do(r, http.MethodPost, miss, map[string]any{"author": "a", "body": "b"}), http.StatusNotFound, "NOT_FOUND")
		assertError(t, do(r, http.MethodDelete, miss+"/"+c1, nil), http.StatusNotFound, "NOT_FOUND")
	})

	t.Run("body validated before task existence (400 beats 404)", func(t *testing.T) {
		assertError(t, do(r, http.MethodPost, "/api/v1/tasks/"+missingID+"/comments", map[string]any{}), http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("delete comment 204 then gone", func(t *testing.T) {
		w := do(r, http.MethodDelete, base+"/"+c1, nil)
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Empty(t, w.Body.String())
		for _, cm := range do(r, http.MethodGet, base, nil).json(t)["comments"].([]any) {
			assert.NotEqual(t, c1, cm.(map[string]any)["id"])
		}
		e := assertError(t, do(r, http.MethodDelete, base+"/"+c1, nil), http.StatusNotFound, "NOT_FOUND")
		assert.Equal(t, "comment with ID "+c1+" not found on task "+id, e["message"])
	})

	t.Run("comment is scoped to its task", func(t *testing.T) {
		other := createTask(t, r, map[string]any{"title": "Other"})["id"].(string)
		e := assertError(t, do(r, http.MethodDelete, "/api/v1/tasks/"+other+"/comments/"+c2, nil), http.StatusNotFound, "NOT_FOUND")
		assert.Contains(t, e["message"], "comment with ID "+c2+" not found on task "+other)
		assert.JSONEq(t, `{"comments":[],"total":0}`, do(r, http.MethodGet, "/api/v1/tasks/"+other+"/comments", nil).Body.String())
	})

	t.Run("comments unreachable after task delete", func(t *testing.T) {
		do(r, http.MethodDelete, "/api/v1/tasks/"+id, nil)
		assertError(t, do(r, http.MethodGet, base, nil), http.StatusNotFound, "NOT_FOUND")
	})
}

// --------------------------------------------------------- routing quirks

func TestRoutingBehavior(t *testing.T) {
	r, _ := testutil.NewRouter(t)

	t.Run("unknown route is plain-text 404", func(t *testing.T) {
		w := do(r, http.MethodGet, "/nope", nil)
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Equal(t, "404 page not found", w.Body.String())
	})

	t.Run("unsupported method on known path is 404 (no 405 handling)", func(t *testing.T) {
		w := do(r, http.MethodPut, "/api/v1/tasks", nil)
		assert.Equal(t, http.StatusNotFound, w.Code)
		w = do(r, http.MethodPost, "/health", nil)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("trailing slash redirects", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks/", nil)
		assert.Equal(t, http.StatusMovedPermanently, w.Code)
		assert.Equal(t, "/api/v1/tasks", w.Header().Get("Location"))
		w = do(r, http.MethodPost, "/api/v1/tasks/", map[string]any{"title": "x"})
		assert.Equal(t, http.StatusTemporaryRedirect, w.Code)
		assert.Equal(t, "/api/v1/tasks", w.Header().Get("Location"))
	})

	t.Run("search and stats are not captured by /:id", func(t *testing.T) {
		assert.Contains(t, do(r, http.MethodGet, "/api/v1/tasks/stats", nil).json(t), "by_status")
		assert.Contains(t, do(r, http.MethodGet, "/api/v1/tasks/search?q=go", nil).json(t), "query")
	})
}

// ------------------------------------------------------------------- CORS

func TestCORSMiddleware(t *testing.T) {
	r, _ := testutil.NewRouter(t, server.CORSMiddleware())
	const (
		methods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"
		headers = "Origin, Content-Type, Accept, Authorization"
	)

	assertCORS := func(t *testing.T, w resp) {
		assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))
		assert.Equal(t, methods, w.Header().Get("Access-Control-Allow-Methods"))
		assert.Equal(t, headers, w.Header().Get("Access-Control-Allow-Headers"))
		assert.Empty(t, w.Header().Get("Access-Control-Allow-Credentials"))
		assert.Empty(t, w.Header().Get("Access-Control-Max-Age"))
	}

	t.Run("headers on normal responses", func(t *testing.T) {
		for _, p := range []string{"/health", "/api/v1/tasks", "/api/v1/tasks/" + missingID} {
			w := do(r, http.MethodGet, p, nil, "Origin", "http://example.com")
			assertCORS(t, w)
		}
		assertCORS(t, do(r, http.MethodPost, "/api/v1/tasks", map[string]any{}))
	})

	t.Run("OPTIONS returns 204 with empty body", func(t *testing.T) {
		for _, p := range []string{"/health", "/api/v1/tasks", "/api/v1/tasks/" + missingID, "/api/v1/tasks/x/comments/y", "/unknown"} {
			w := do(r, http.MethodOptions, p, nil, "Origin", "http://example.com", "Access-Control-Request-Method", "POST")
			assert.Equal(t, http.StatusNoContent, w.Code, p)
			assert.Empty(t, w.Body.String())
			assertCORS(t, w)
		}
	})

	t.Run("without middleware no CORS headers and OPTIONS is 404", func(t *testing.T) {
		plain, _ := testutil.NewRouter(t)
		w := do(plain, http.MethodGet, "/health", nil)
		assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
		w = do(plain, http.MethodOptions, "/health", nil)
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}
