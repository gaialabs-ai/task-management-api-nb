package server_test

import (
	"net/http"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

type invalidCase struct {
	name  string
	body  interface{}
	field string
}

func tagsOf(n int) []string {
	tags := make([]string, n)
	for i := range tags {
		tags[i] = "t"
	}
	return tags
}

func TestHealth(t *testing.T) {
	w := do(t, newTestRouter(t), http.MethodGet, "/health", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestCreateTask(t *testing.T) {
	r := newTestRouter(t)

	valid := []struct {
		name string
		body interface{}
	}{
		{"minimal", map[string]interface{}{"title": "x"}},
		{"title at max", map[string]interface{}{"title": repeat("a", 200)}},
		{"all fields", map[string]interface{}{
			"title": "t", "description": repeat("d", 5000), "priority": "critical",
			"tags": tagsOf(20), "assigned_to": "bob", "due_date": "2030-01-02T03:04:05Z",
		}},
		{"tag at max length", map[string]interface{}{"title": "t", "tags": []string{repeat("a", 50)}}},
	}
	for _, tc := range valid {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			w := do(t, r, http.MethodPost, "/api/v1/tasks", tc.body)
			if w.Code != http.StatusCreated {
				t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
			}
			if w.Header().Get("Location") == "" {
				t.Fatal("missing Location header")
			}
		})
	}

	invalid := []invalidCase{
		{"missing title", map[string]interface{}{}, "title"},
		{"empty title", map[string]interface{}{"title": ""}, "title"},
		{"title too long", map[string]interface{}{"title": repeat("a", 201)}, "title"},
		{"description too long", map[string]interface{}{"title": "t", "description": repeat("d", 5001)}, "description"},
		{"bad priority", map[string]interface{}{"title": "t", "priority": "urgent"}, "priority"},
		{"too many tags", map[string]interface{}{"title": "t", "tags": tagsOf(21)}, "tags"},
		{"empty tag", map[string]interface{}{"title": "t", "tags": []string{"ok", ""}}, "tags[1]"},
		{"tag too long", map[string]interface{}{"title": "t", "tags": []string{repeat("a", 51)}}, "tags[0]"},
		{"empty assigned_to", map[string]interface{}{"title": "t", "assigned_to": ""}, "assigned_to"},
		{"assigned_to too long", map[string]interface{}{"title": "t", "assigned_to": repeat("a", 101)}, "assigned_to"},
		{"wrong type", map[string]interface{}{"title": 5}, "title"},
		{"unknown field", map[string]interface{}{"title": "t", "bogus": 1}, "bogus"},
		{"malformed json", `{"title": `, ""},
		{"empty body", ``, ""},
		{"trailing data", `{"title":"t"}{"title":"u"}`, ""},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			w := do(t, r, http.MethodPost, "/api/v1/tasks", tc.body)
			assertError(t, w, http.StatusBadRequest, "VALIDATION_ERROR", tc.field)
		})
	}
}

func TestCreateTaskBodyTooLarge(t *testing.T) {
	r := newTestRouter(t)
	body := `{"title":"t","description":"` + repeat("a", 2<<20) + `"}`
	w := do(t, r, http.MethodPost, "/api/v1/tasks", body)
	assertError(t, w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "")
}

func TestGetDeleteTaskIDs(t *testing.T) {
	r := newTestRouter(t)
	task := createTask(t, r, map[string]interface{}{"title": "t"})

	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		t.Run(method+"/malformed id is 400", func(t *testing.T) {
			w := do(t, r, method, "/api/v1/tasks/not-a-uuid", nil)
			assertError(t, w, http.StatusBadRequest, "VALIDATION_ERROR", "id")
		})
		t.Run(method+"/unknown valid id is 404", func(t *testing.T) {
			w := do(t, r, method, "/api/v1/tasks/"+unknownUUID, nil)
			assertError(t, w, http.StatusNotFound, "NOT_FOUND", "")
		})
	}

	if w := do(t, r, http.MethodGet, "/api/v1/tasks/"+task.ID, nil); w.Code != http.StatusOK {
		t.Fatalf("get existing: %d", w.Code)
	}
	if w := do(t, r, http.MethodDelete, "/api/v1/tasks/"+task.ID, nil); w.Code != http.StatusNoContent {
		t.Fatalf("delete existing: %d", w.Code)
	}
	if w := do(t, r, http.MethodGet, "/api/v1/tasks/"+task.ID, nil); w.Code != http.StatusNotFound {
		t.Fatalf("get after delete: %d", w.Code)
	}
}

func TestUpdateTask(t *testing.T) {
	r := newTestRouter(t)
	task := createTask(t, r, map[string]interface{}{"title": "t"})
	path := "/api/v1/tasks/" + task.ID

	valid := []map[string]interface{}{
		{},
		{"title": "new"},
		{"status": "on_hold", "priority": "low"},
		{"description": "", "tags": []string{"a"}},
	}
	for i, body := range valid {
		w := do(t, r, http.MethodPut, path, body)
		if w.Code != http.StatusOK {
			t.Fatalf("valid[%d]: status %d body %s", i, w.Code, w.Body.String())
		}
	}

	invalid := []invalidCase{
		{"empty title", map[string]interface{}{"title": ""}, "title"},
		{"title too long", map[string]interface{}{"title": repeat("a", 201)}, "title"},
		{"bad status", map[string]interface{}{"status": "done"}, "status"},
		{"bad priority", map[string]interface{}{"priority": "urgent"}, "priority"},
		{"description too long", map[string]interface{}{"description": repeat("d", 5001)}, "description"},
		{"too many tags", map[string]interface{}{"tags": tagsOf(21)}, "tags"},
		{"tag too long", map[string]interface{}{"tags": []string{repeat("a", 51)}}, "tags[0]"},
		{"unknown field", map[string]interface{}{"nope": true}, "nope"},
		{"malformed json", `[`, ""},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			assertError(t, do(t, r, http.MethodPut, path, tc.body), http.StatusBadRequest, "VALIDATION_ERROR", tc.field)
		})
	}

	t.Run("malformed id", func(t *testing.T) {
		assertError(t, do(t, r, http.MethodPut, "/api/v1/tasks/xyz", map[string]interface{}{}), http.StatusBadRequest, "VALIDATION_ERROR", "id")
	})
	t.Run("unknown id", func(t *testing.T) {
		assertError(t, do(t, r, http.MethodPut, "/api/v1/tasks/"+unknownUUID, map[string]interface{}{"title": "x"}), http.StatusNotFound, "NOT_FOUND", "")
	})
}

func TestUpdateTaskStatus(t *testing.T) {
	r := newTestRouter(t)
	task := createTask(t, r, map[string]interface{}{"title": "t"})
	path := "/api/v1/tasks/" + task.ID + "/status"

	for _, s := range []models.TaskStatus{"pending", "in_progress", "completed", "cancelled", "on_hold"} {
		w := do(t, r, http.MethodPatch, path, map[string]interface{}{"status": s})
		if w.Code != http.StatusOK {
			t.Fatalf("status %q: %d %s", s, w.Code, w.Body.String())
		}
	}

	invalid := []invalidCase{
		{"missing status", map[string]interface{}{}, "status"},
		{"bad status", map[string]interface{}{"status": "done"}, "status"},
		{"unknown field", map[string]interface{}{"status": "pending", "x": 1}, "x"},
		{"malformed", `{`, ""},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			assertError(t, do(t, r, http.MethodPatch, path, tc.body), http.StatusBadRequest, "VALIDATION_ERROR", tc.field)
		})
	}
	assertError(t, do(t, r, http.MethodPatch, "/api/v1/tasks/bad/status", map[string]interface{}{"status": "pending"}), http.StatusBadRequest, "VALIDATION_ERROR", "id")
	assertError(t, do(t, r, http.MethodPatch, "/api/v1/tasks/"+unknownUUID+"/status", map[string]interface{}{"status": "pending"}), http.StatusNotFound, "NOT_FOUND", "")
}

func TestListTasksQuery(t *testing.T) {
	r := newTestRouter(t)

	valid := []string{
		"", "?page_size=1", "?page_size=100", "?status=pending", "?sort_order=priority_desc",
		"?assigned_to=bob&tags=a,b", "?status=completed&sort_order=due_date_asc&page_size=5",
	}
	for _, q := range valid {
		if w := do(t, r, http.MethodGet, "/api/v1/tasks"+q, nil); w.Code != http.StatusOK {
			t.Fatalf("%q: %d %s", q, w.Code, w.Body.String())
		}
	}

	invalid := []struct{ q, field string }{
		{"?page_size=0", "page_size"},
		{"?page_size=101", "page_size"},
		{"?page_size=-1", "page_size"},
		{"?status=bogus", "status"},
		{"?sort_order=sideways", "sort_order"},
	}
	for _, tc := range invalid {
		t.Run(tc.q, func(t *testing.T) {
			assertError(t, do(t, r, http.MethodGet, "/api/v1/tasks"+tc.q, nil), http.StatusBadRequest, "VALIDATION_ERROR", tc.field)
		})
	}
	t.Run("non-numeric page_size", func(t *testing.T) {
		assertError(t, do(t, r, http.MethodGet, "/api/v1/tasks?page_size=abc", nil), http.StatusBadRequest, "VALIDATION_ERROR", "")
	})
}

func TestSearchTasksQuery(t *testing.T) {
	r := newTestRouter(t)

	for _, q := range []string{"?q=go", "?q=go&page_size=100", "?q=" + repeat("a", 200)} {
		if w := do(t, r, http.MethodGet, "/api/v1/tasks/search"+q, nil); w.Code != http.StatusOK {
			t.Fatalf("%q: %d %s", q, w.Code, w.Body.String())
		}
	}

	invalid := []struct{ q, field string }{
		{"", "q"},
		{"?q=", "q"},
		{"?q=" + repeat("a", 201), "q"},
		{"?q=go&page_size=0", "page_size"},
		{"?q=go&page_size=101", "page_size"},
	}
	for _, tc := range invalid {
		t.Run(tc.q, func(t *testing.T) {
			assertError(t, do(t, r, http.MethodGet, "/api/v1/tasks/search"+tc.q, nil), http.StatusBadRequest, "VALIDATION_ERROR", tc.field)
		})
	}
}

func TestStats(t *testing.T) {
	w := do(t, newTestRouter(t), http.MethodGet, "/api/v1/tasks/stats", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var stats models.TaskStats
	decode(t, w, &stats)
	if stats.Total != 2 {
		t.Fatalf("total = %d, want 2 sample tasks", stats.Total)
	}
}

func TestComments(t *testing.T) {
	r := newTestRouter(t)
	task := createTask(t, r, map[string]interface{}{"title": "t"})
	base := "/api/v1/tasks/" + task.ID + "/comments"

	w := do(t, r, http.MethodPost, base, map[string]interface{}{"author": "a", "body": "b"})
	if w.Code != http.StatusCreated {
		t.Fatalf("create comment: %d %s", w.Code, w.Body.String())
	}
	var comment models.Comment
	decode(t, w, &comment)

	w = do(t, r, http.MethodGet, base, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d", w.Code)
	}
	var list models.ListCommentsResponse
	decode(t, w, &list)
	if list.Total != 1 {
		t.Fatalf("total = %d", list.Total)
	}

	invalid := []invalidCase{
		{"missing author", map[string]interface{}{"body": "b"}, "author"},
		{"missing body", map[string]interface{}{"author": "a"}, "body"},
		{"author too long", map[string]interface{}{"author": repeat("a", 101), "body": "b"}, "author"},
		{"body too long", map[string]interface{}{"author": "a", "body": repeat("b", 5001)}, "body"},
		{"unknown field", map[string]interface{}{"author": "a", "body": "b", "x": 1}, "x"},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			assertError(t, do(t, r, http.MethodPost, base, tc.body), http.StatusBadRequest, "VALIDATION_ERROR", tc.field)
		})
	}

	t.Run("author and body at max", func(t *testing.T) {
		w := do(t, r, http.MethodPost, base, map[string]interface{}{"author": repeat("a", 100), "body": repeat("b", 5000)})
		if w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	})

	t.Run("malformed task id", func(t *testing.T) {
		assertError(t, do(t, r, http.MethodGet, "/api/v1/tasks/bad/comments", nil), http.StatusBadRequest, "VALIDATION_ERROR", "id")
		assertError(t, do(t, r, http.MethodPost, "/api/v1/tasks/bad/comments", map[string]interface{}{"author": "a", "body": "b"}), http.StatusBadRequest, "VALIDATION_ERROR", "id")
	})
	t.Run("unknown task id", func(t *testing.T) {
		assertError(t, do(t, r, http.MethodGet, "/api/v1/tasks/"+unknownUUID+"/comments", nil), http.StatusNotFound, "NOT_FOUND", "")
		assertError(t, do(t, r, http.MethodPost, "/api/v1/tasks/"+unknownUUID+"/comments", map[string]interface{}{"author": "a", "body": "b"}), http.StatusNotFound, "NOT_FOUND", "")
	})

	t.Run("delete", func(t *testing.T) {
		assertError(t, do(t, r, http.MethodDelete, "/api/v1/tasks/"+task.ID+"/comments/bad", nil), http.StatusBadRequest, "VALIDATION_ERROR", "commentId")
		assertError(t, do(t, r, http.MethodDelete, "/api/v1/tasks/bad/comments/"+comment.ID, nil), http.StatusBadRequest, "VALIDATION_ERROR", "id")
		assertError(t, do(t, r, http.MethodDelete, "/api/v1/tasks/"+task.ID+"/comments/"+unknownUUID, nil), http.StatusNotFound, "NOT_FOUND", "")
		assertError(t, do(t, r, http.MethodDelete, "/api/v1/tasks/"+unknownUUID+"/comments/"+comment.ID, nil), http.StatusNotFound, "NOT_FOUND", "")
		if w := do(t, r, http.MethodDelete, "/api/v1/tasks/"+task.ID+"/comments/"+comment.ID, nil); w.Code != http.StatusNoContent {
			t.Fatalf("delete: %d", w.Code)
		}
	})
}
