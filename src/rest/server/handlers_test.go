package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

func newRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(services.NewTaskService()).RegisterRoutes(r)
	return r
}

func do(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var rdr *bytes.Reader
	if body != "" {
		rdr = bytes.NewReader([]byte(body))
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func parseErr(t *testing.T, w *httptest.ResponseRecorder) errBody {
	t.Helper()
	var e errBody
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &e), w.Body.String())
	return e
}

// assertValidation asserts a 400 VALIDATION_ERROR whose details include each wanted field.
func assertValidation(t *testing.T, w *httptest.ResponseRecorder, wantFields ...string) {
	t.Helper()
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	e := parseErr(t, w)
	assert.Equal(t, "VALIDATION_ERROR", e.Error.Code)
	assert.NotEmpty(t, e.Error.Message)
	require.NotEmpty(t, e.Error.Details)
	got := map[string]bool{}
	for _, d := range e.Error.Details {
		assert.NotEmpty(t, d.Field)
		assert.NotEmpty(t, d.Message)
		got[d.Field] = true
	}
	for _, f := range wantFields {
		assert.True(t, got[f], "expected detail for field %q, got %+v", f, e.Error.Details)
	}
}

func createTask(t *testing.T, r http.Handler, body string) models.Task {
	t.Helper()
	w := do(r, "POST", "/api/v1/tasks", body)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var task models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))
	return task
}

func TestHealth(t *testing.T) {
	w := do(newRouter(), "GET", "/health", "")
	assert.Equal(t, 200, w.Code)
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &m))
	assert.Equal(t, "healthy", m["status"])
}

func TestListTasksValidation(t *testing.T) {
	r := newRouter()
	tests := []struct {
		name, query string
		field       string
	}{
		{"page_size 0", "page_size=0", "page_size"},
		{"page_size 101", "page_size=101", "page_size"},
		{"page_size negative", "page_size=-1", "page_size"},
		{"page_size not a number", "page_size=abc", "query"},
		{"bad status", "status=bogus", "status"},
		{"bad sort_order", "sort_order=bogus", "sort_order"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(r, "GET", "/api/v1/tasks?"+tt.query, "")
			assertValidation(t, w, tt.field)
		})
	}

	t.Run("multiple errors", func(t *testing.T) {
		w := do(r, "GET", "/api/v1/tasks?page_size=5&status=x&sort_order=y", "")
		assertValidation(t, w, "status", "sort_order")
	})
}

func TestListTasksValid(t *testing.T) {
	r := newRouter()
	for _, q := range []string{"", "?page_size=1", "?page_size=100", "?status=pending", "?sort_order=priority_desc", "?tags=go&assigned_to=x"} {
		w := do(r, "GET", "/api/v1/tasks"+q, "")
		assert.Equal(t, 200, w.Code, q)
	}
	w := do(r, "GET", "/api/v1/tasks?page_size=1&sort_order=created_at_asc", "")
	var resp models.ListTasksResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Len(t, resp.Tasks, 1)
	assert.Equal(t, 2, resp.TotalCount)
	assert.Equal(t, "1", resp.NextPageToken)
	resp = models.ListTasksResponse{}
	w = do(r, "GET", "/api/v1/tasks?page_size=1&page_token=1&sort_order=created_at_asc", "")
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Len(t, resp.Tasks, 1)
	assert.Empty(t, resp.NextPageToken)
}

func TestSearchTasks(t *testing.T) {
	r := newRouter()
	for name, q := range map[string]struct{ query, field string }{
		"missing q":      {"", "q"},
		"empty q":        {"q=", "q"},
		"blank q":        {"q=%20%20", "q"},
		"page_size 0":    {"q=go&page_size=0", "page_size"},
		"page_size 101":  {"q=go&page_size=101", "page_size"},
		"page_size junk": {"q=go&page_size=x", "query"},
	} {
		t.Run(name, func(t *testing.T) {
			assertValidation(t, do(r, "GET", "/api/v1/tasks/search?"+q.query, ""), q.field)
		})
	}

	t.Run("valid", func(t *testing.T) {
		w := do(r, "GET", "/api/v1/tasks/search?q=GO&page_size=1", "")
		require.Equal(t, 200, w.Code)
		var resp models.SearchTasksResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "GO", resp.Query)
		assert.Equal(t, 2, resp.TotalCount)
		assert.Len(t, resp.Tasks, 1)
	})
	t.Run("no match", func(t *testing.T) {
		w := do(r, "GET", "/api/v1/tasks/search?q=zzzzqq", "")
		require.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), `"tasks":[]`)
	})
}

func TestStats(t *testing.T) {
	r := newRouter()
	w := do(r, "GET", "/api/v1/tasks/stats", "")
	require.Equal(t, 200, w.Code)
	var st models.TaskStats
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	assert.Equal(t, 2, st.Total)
	assert.Len(t, st.ByStatus, 5)
	assert.Len(t, st.ByPriority, 4)
	assert.Equal(t, 2, st.ByStatus[models.TaskStatusPending])
}

func TestCreateTaskRegression(t *testing.T) {
	r := newRouter()
	w := do(r, "POST", "/api/v1/tasks", `{"title":"Hello"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	var task models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))
	assert.Equal(t, "/api/v1/tasks/"+task.ID, w.Header().Get("Location"))
	assert.Equal(t, "Hello", task.Title)
	assert.Equal(t, models.TaskPriorityMedium, task.Priority)
	assert.Equal(t, models.TaskStatusPending, task.Status)
	assert.Equal(t, "system", task.CreatedBy)
	assert.Contains(t, w.Body.String(), `"tags":[]`)
	assert.NotContains(t, w.Body.String(), "completed_at")
	assert.NotContains(t, w.Body.String(), "due_date")

	w = do(r, "POST", "/api/v1/tasks", `{"title":"Full","description":"d","priority":"critical","tags":["a","b"],"assigned_to":"bob","due_date":"2030-05-01T10:00:00Z"}`)
	require.Equal(t, 201, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))
	assert.Equal(t, models.TaskPriorityCritical, task.Priority)
	assert.Equal(t, []string{"a", "b"}, task.Tags)
	assert.Equal(t, "bob", *task.AssignedTo)
	assert.Equal(t, 2030, task.DueDate.Year())

	// boundary-valid titles
	assert.Equal(t, 201, do(r, "POST", "/api/v1/tasks", `{"title":"a"}`).Code)
	assert.Equal(t, 201, do(r, "POST", "/api/v1/tasks", `{"title":"`+strings.Repeat("a", 200)+`"}`).Code)

	// created task is fetchable and appears in list
	w = do(r, "GET", "/api/v1/tasks/"+task.ID, "")
	assert.Equal(t, 200, w.Code)
}

func TestCreateTaskValidation(t *testing.T) {
	r := newRouter()
	tests := []struct {
		name, body string
		fields     []string
	}{
		{"missing title", `{}`, []string{"title"}},
		{"empty title", `{"title":""}`, []string{"title"}},
		{"201 char title", `{"title":"` + strings.Repeat("a", 201) + `"}`, []string{"title"}},
		{"whitespace title", `{"title":"   "}`, []string{"title"}},
		{"long description", `{"title":"x","description":"` + strings.Repeat("d", 2001) + `"}`, []string{"description"}},
		{"bad priority", `{"title":"x","priority":"urgent"}`, []string{"priority"}},
		{"too many tags", `{"title":"x","tags":[` + strings.TrimSuffix(strings.Repeat(`"a",`, 21), ",") + `]}`, []string{"tags"}},
		{"long tag", `{"title":"x","tags":["` + strings.Repeat("a", 51) + `"]}`, []string{"tags[0]"}},
		{"blank tag", `{"title":"x","tags":[" "]}`, []string{"tags[0]"}},
		{"due date out of range", `{"title":"x","due_date":"3000-01-01T00:00:00Z"}`, []string{"due_date"}},
		{"due date bad format", `{"title":"x","due_date":"tomorrow"}`, nil},
		{"title wrong type", `{"title":5}`, []string{"title"}},
		{"multiple", `{"title":" ","priority":"nope"}`, []string{"title", "priority"}},
		{"malformed JSON", `{"title":`, []string{"body"}},
		{"not JSON", `garbage`, []string{"body"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidation(t, do(r, "POST", "/api/v1/tasks", tt.body), tt.fields...)
		})
	}
	t.Run("empty body", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/v1/tasks", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assertValidation(t, w, "body")
	})
}

func TestGetTask(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"g"}`)
	w := do(r, "GET", "/api/v1/tasks/"+task.ID, "")
	require.Equal(t, 200, w.Code)
	var got models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, task.ID, got.ID)

	assertValidation(t, do(r, "GET", "/api/v1/tasks/not-a-uuid", ""), "id")

	w = do(r, "GET", "/api/v1/tasks/"+uuid.NewString(), "")
	require.Equal(t, 404, w.Code)
	assert.Equal(t, "NOT_FOUND", parseErr(t, w).Error.Code)
}

func TestUpdateTask(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"orig","tags":["a"]}`)
	path := "/api/v1/tasks/" + task.ID

	t.Run("valid", func(t *testing.T) {
		w := do(r, "PUT", path, `{"title":"new","description":"dd","priority":"low","status":"in_progress","tags":["x"],"assigned_to":"al","due_date":"2030-01-01T00:00:00Z"}`)
		require.Equal(t, 200, w.Code, w.Body.String())
		var got models.Task
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "new", got.Title)
		assert.Equal(t, models.TaskPriorityLow, got.Priority)
		assert.Equal(t, models.TaskStatusInProgress, got.Status)
		assert.Equal(t, []string{"x"}, got.Tags)
	})
	t.Run("empty object is a no-op", func(t *testing.T) {
		w := do(r, "PUT", path, `{}`)
		require.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), `"title":"new"`)
	})
	t.Run("completing sets completed_at", func(t *testing.T) {
		w := do(r, "PUT", path, `{"status":"completed"}`)
		require.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), "completed_at")
	})

	tests := []struct {
		name, body string
		fields     []string
	}{
		{"empty title", `{"title":""}`, []string{"title"}},
		{"201 title", `{"title":"` + strings.Repeat("a", 201) + `"}`, []string{"title"}},
		{"whitespace title", `{"title":"  "}`, []string{"title"}},
		{"bad status", `{"status":"bogus"}`, []string{"status"}},
		{"bad priority", `{"priority":"bogus"}`, []string{"priority"}},
		{"long description", `{"description":"` + strings.Repeat("d", 2001) + `"}`, []string{"description"}},
		{"too many tags", `{"tags":[` + strings.TrimSuffix(strings.Repeat(`"a",`, 21), ",") + `]}`, []string{"tags"}},
		{"long tag", `{"tags":["` + strings.Repeat("a", 51) + `"]}`, []string{"tags[0]"}},
		{"bad due date", `{"due_date":"1900-01-01T00:00:00Z"}`, []string{"due_date"}},
		{"wrong type", `{"title":123}`, []string{"title"}},
		{"malformed JSON", `{`, []string{"body"}},
		{"multiple", `{"title":" ","status":"x"}`, []string{"title", "status"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidation(t, do(r, "PUT", path, tt.body), tt.fields...)
		})
	}

	t.Run("invalid uuid", func(t *testing.T) {
		assertValidation(t, do(r, "PUT", "/api/v1/tasks/abc", `{"title":"x"}`), "id")
	})
	t.Run("invalid uuid takes precedence over body", func(t *testing.T) {
		assertValidation(t, do(r, "PUT", "/api/v1/tasks/abc", `{`), "id")
	})
	t.Run("unknown id 404", func(t *testing.T) {
		w := do(r, "PUT", "/api/v1/tasks/"+uuid.NewString(), `{"title":"x"}`)
		require.Equal(t, 404, w.Code)
		assert.Equal(t, "NOT_FOUND", parseErr(t, w).Error.Code)
	})
	t.Run("invalid body checked before 404", func(t *testing.T) {
		assertValidation(t, do(r, "PUT", "/api/v1/tasks/"+uuid.NewString(), `{"title":""}`), "title")
	})
}

func TestUpdateTaskStatus(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"s"}`)
	path := "/api/v1/tasks/" + task.ID + "/status"

	for _, s := range []string{"in_progress", "on_hold", "cancelled", "pending", "completed"} {
		w := do(r, "PATCH", path, `{"status":"`+s+`"}`)
		require.Equal(t, 200, w.Code, s)
		assert.Contains(t, w.Body.String(), `"status":"`+s+`"`)
	}
	w := do(r, "PATCH", path, `{"status":"completed"}`)
	assert.Contains(t, w.Body.String(), "completed_at")

	tests := []struct {
		name, body string
		field      string
	}{
		{"missing status", `{}`, "status"},
		{"empty status", `{"status":""}`, "status"},
		{"bad status", `{"status":"done"}`, "status"},
		{"wrong type", `{"status":1}`, "status"},
		{"malformed", `{"status"`, "body"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidation(t, do(r, "PATCH", path, tt.body), tt.field)
		})
	}
	assertValidation(t, do(r, "PATCH", "/api/v1/tasks/xyz/status", `{"status":"pending"}`), "id")
	w = do(r, "PATCH", "/api/v1/tasks/"+uuid.NewString()+"/status", `{"status":"pending"}`)
	require.Equal(t, 404, w.Code)
	assert.Equal(t, "NOT_FOUND", parseErr(t, w).Error.Code)
}

func TestDeleteTask(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"d"}`)
	w := do(r, "DELETE", "/api/v1/tasks/"+task.ID, "")
	assert.Equal(t, 204, w.Code)
	assert.Empty(t, w.Body.String())
	assert.Equal(t, 404, do(r, "GET", "/api/v1/tasks/"+task.ID, "").Code)
	assert.Equal(t, 404, do(r, "DELETE", "/api/v1/tasks/"+task.ID, "").Code)
	assertValidation(t, do(r, "DELETE", "/api/v1/tasks/nope", ""), "id")
}

func TestComments(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"c"}`)
	base := "/api/v1/tasks/" + task.ID + "/comments"

	// empty list
	w := do(r, "GET", base, "")
	require.Equal(t, 200, w.Code)
	assert.JSONEq(t, `{"comments":[],"total":0}`, w.Body.String())

	// add
	w = do(r, "POST", base, `{"author":"bob","body":"hello"}`)
	require.Equal(t, 201, w.Code, w.Body.String())
	var c models.Comment
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &c))
	assert.Equal(t, task.ID, c.TaskID)
	assert.Equal(t, "bob", c.Author)

	// boundaries valid
	assert.Equal(t, 201, do(r, "POST", base, `{"author":"`+strings.Repeat("a", 100)+`","body":"`+strings.Repeat("b", 5000)+`"}`).Code)

	w = do(r, "GET", base, "")
	var list models.ListCommentsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Equal(t, 2, list.Total)

	tests := []struct {
		name, body string
		fields     []string
	}{
		{"missing author", `{"body":"x"}`, []string{"author"}},
		{"missing body", `{"author":"x"}`, []string{"body"}},
		{"both missing", `{}`, []string{"author", "body"}},
		{"blank author", `{"author":"  ","body":"x"}`, []string{"author"}},
		{"blank body", `{"author":"a","body":"  "}`, []string{"body"}},
		{"author 101", `{"author":"` + strings.Repeat("a", 101) + `","body":"x"}`, []string{"author"}},
		{"body 5001", `{"author":"a","body":"` + strings.Repeat("b", 5001) + `"}`, []string{"body"}},
		{"wrong type", `{"author":1,"body":"x"}`, []string{"author"}},
		{"malformed", `{`, []string{"body"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidation(t, do(r, "POST", base, tt.body), tt.fields...)
		})
	}

	t.Run("invalid task id", func(t *testing.T) {
		assertValidation(t, do(r, "GET", "/api/v1/tasks/bad/comments", ""), "id")
		assertValidation(t, do(r, "POST", "/api/v1/tasks/bad/comments", `{"author":"a","body":"b"}`), "id")
		assertValidation(t, do(r, "DELETE", "/api/v1/tasks/bad/comments/"+uuid.NewString(), ""), "id")
	})
	t.Run("unknown task 404", func(t *testing.T) {
		u := "/api/v1/tasks/" + uuid.NewString() + "/comments"
		assert.Equal(t, 404, do(r, "GET", u, "").Code)
		assert.Equal(t, 404, do(r, "POST", u, `{"author":"a","body":"b"}`).Code)
		assert.Equal(t, 404, do(r, "DELETE", u+"/"+uuid.NewString(), "").Code)
	})

	t.Run("delete", func(t *testing.T) {
		assertValidation(t, do(r, "DELETE", base+"/not-a-uuid", ""), "commentId")
		w := do(r, "DELETE", base+"/"+uuid.NewString(), "")
		require.Equal(t, 404, w.Code)
		assert.Equal(t, "NOT_FOUND", parseErr(t, w).Error.Code)

		w = do(r, "DELETE", base+"/"+c.ID, "")
		assert.Equal(t, 204, w.Code)
		assert.Equal(t, 404, do(r, "DELETE", base+"/"+c.ID, "").Code)
		w = do(r, "GET", base, "")
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
		assert.Equal(t, 1, list.Total)
	})
}

func TestToFieldErrorsFallbacks(t *testing.T) {
	got := toFieldErrors(assert.AnError, "query")
	assert.Equal(t, []models.FieldError{{Field: "query", Message: "invalid query"}}, got)
}
