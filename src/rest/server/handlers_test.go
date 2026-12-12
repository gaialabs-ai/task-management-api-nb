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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const unknownUUID = "11111111-2222-3333-4444-555555555555"

func newRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(services.NewTaskService()).RegisterRoutes(r)
	return r
}

func do(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body == "" {
		rd = bytes.NewReader(nil)
	} else {
		rd = bytes.NewReader([]byte(body))
	}
	req := httptest.NewRequest(method, path, rd)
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

// assertValidationError asserts a 400 VALIDATION_ERROR whose detail fields include wantFields.
func assertValidationError(t *testing.T, w *httptest.ResponseRecorder, wantFields ...string) {
	t.Helper()
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	var eb errBody
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &eb), w.Body.String())
	assert.Equal(t, "VALIDATION_ERROR", eb.Error.Code)
	assert.Equal(t, "validation failed", eb.Error.Message)
	require.NotEmpty(t, eb.Error.Details)
	got := map[string]bool{}
	for _, d := range eb.Error.Details {
		assert.NotEmpty(t, d.Field)
		assert.NotEmpty(t, d.Message)
		got[d.Field] = true
	}
	for _, f := range wantFields {
		assert.True(t, got[f], "expected detail for field %q in %s", f, w.Body.String())
	}
}

func assertNotFound(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	var eb errBody
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &eb))
	assert.Equal(t, "NOT_FOUND", eb.Error.Code)
	assert.NotEmpty(t, eb.Error.Message)
}

func createTask(t *testing.T, r http.Handler, body string) models.Task {
	t.Helper()
	w := do(r, http.MethodPost, "/api/v1/tasks", body)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var task models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))
	return task
}

func tagsJSON(n int, tag string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = `"` + tag + `"`
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func TestHealth(t *testing.T) {
	w := do(newRouter(), http.MethodGet, "/health", "")
	require.Equal(t, http.StatusOK, w.Code)
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &m))
	assert.Equal(t, "healthy", m["status"])
	assert.Equal(t, "task-api-go", m["service"])
	assert.Contains(t, m, "process")
}

// ---------- 400 validation tests per endpoint ----------

func TestListTasksValidation(t *testing.T) {
	r := newRouter()
	tests := []struct {
		name, query string
		fields      []string
	}{
		{"invalid status", "status=bogus", []string{"status"}},
		{"invalid sort_order", "sort_order=random", []string{"sort_order"}},
		{"page_size 0", "page_size=0", []string{"page_size"}},
		{"page_size 101", "page_size=101", []string{"page_size"}},
		{"page_size negative", "page_size=-5", []string{"page_size"}},
		{"page_size non-numeric", "page_size=abc", nil},
		{"status and sort_order together", "status=x&sort_order=y", []string{"status", "sort_order"}},
		{"binding error reported first", "status=x&page_size=0", []string{"page_size"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(r, http.MethodGet, "/api/v1/tasks?"+tt.query, "")
			if tt.fields == nil {
				require.Equal(t, http.StatusBadRequest, w.Code)
				var eb errBody
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &eb))
				assert.Equal(t, "VALIDATION_ERROR", eb.Error.Code)
				assert.NotEmpty(t, eb.Error.Details)
				return
			}
			assertValidationError(t, w, tt.fields...)
		})
	}
}

func TestSearchTasksValidation(t *testing.T) {
	r := newRouter()
	tests := []struct {
		name, query string
		fields      []string
	}{
		{"missing q", "", []string{"q"}},
		{"empty q", "q=", []string{"q"}},
		{"blank q", "q=%20%20", []string{"q"}},
		{"page_size 0", "q=go&page_size=0", []string{"page_size"}},
		{"page_size 101", "q=go&page_size=101", []string{"page_size"}},
		{"both", "page_size=101", []string{"q", "page_size"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(r, http.MethodGet, "/api/v1/tasks/search?"+tt.query, "")
			assertValidationError(t, w, tt.fields...)
		})
	}
}

func TestCreateTaskValidation(t *testing.T) {
	r := newRouter()
	tests := []struct {
		name, body string
		fields     []string
	}{
		{"empty title", `{"title":""}`, []string{"title"}},
		{"missing title", `{"description":"x"}`, []string{"title"}},
		{"201-char title", `{"title":"` + strings.Repeat("a", 201) + `"}`, []string{"title"}},
		{"whitespace title", `{"title":"   "}`, []string{"title"}},
		{"invalid priority", `{"title":"t","priority":"urgent"}`, []string{"priority"}},
		{"too many tags", `{"title":"t","tags":` + tagsJSON(21, "a") + `}`, []string{"tags"}},
		{"oversize tag", `{"title":"t","tags":["` + strings.Repeat("a", 51) + `"]}`, []string{"tags[0]"}},
		{"blank tag", `{"title":"t","tags":["ok"," "]}`, []string{"tags[1]"}},
		{"oversize description", `{"title":"t","description":"` + strings.Repeat("a", 5001) + `"}`, []string{"description"}},
		{"zero due date", `{"title":"t","due_date":"0001-01-01T00:00:00Z"}`, []string{"due_date"}},
		{"malformed JSON", `{"title":`, []string{"body"}},
		{"not JSON", `not json`, []string{"body"}},
		{"empty body", ``, []string{"body"}},
		{"wrong type", `{"title":123}`, []string{"title"}},
		{"bad due_date format", `{"title":"t","due_date":"yesterday"}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(r, http.MethodPost, "/api/v1/tasks", tt.body)
			if tt.fields == nil {
				require.Equal(t, http.StatusBadRequest, w.Code)
				var eb errBody
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &eb))
				assert.Equal(t, "VALIDATION_ERROR", eb.Error.Code)
				return
			}
			assertValidationError(t, w, tt.fields...)
		})
	}
}

func TestUpdateTaskValidation(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"orig"}`)
	path := "/api/v1/tasks/" + task.ID
	tests := []struct {
		name, body string
		fields     []string
	}{
		{"empty title", `{"title":""}`, []string{"title"}},
		{"201-char title", `{"title":"` + strings.Repeat("a", 201) + `"}`, []string{"title"}},
		{"whitespace title", `{"title":"  "}`, []string{"title"}},
		{"invalid status", `{"status":"done"}`, []string{"status"}},
		{"invalid priority", `{"priority":"urgent"}`, []string{"priority"}},
		{"too many tags", `{"tags":` + tagsJSON(21, "a") + `}`, []string{"tags"}},
		{"oversize tag", `{"tags":["` + strings.Repeat("a", 51) + `"]}`, []string{"tags[0]"}},
		{"malformed JSON", `{"title"`, []string{"body"}},
		{"empty body", ``, []string{"body"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidationError(t, do(r, http.MethodPut, path, tt.body), tt.fields...)
		})
	}

	t.Run("invalid UUID", func(t *testing.T) {
		assertValidationError(t, do(r, http.MethodPut, "/api/v1/tasks/not-a-uuid", `{"title":"x"}`), "id")
	})
	t.Run("invalid UUID takes precedence over body errors", func(t *testing.T) {
		assertValidationError(t, do(r, http.MethodPut, "/api/v1/tasks/123", `{`), "id")
	})
	t.Run("unknown UUID", func(t *testing.T) {
		assertNotFound(t, do(r, http.MethodPut, "/api/v1/tasks/"+unknownUUID, `{"title":"x"}`))
	})
	t.Run("task unchanged after rejected update", func(t *testing.T) {
		w := do(r, http.MethodGet, path, "")
		var got models.Task
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "orig", got.Title)
	})
}

func TestUpdateTaskStatusValidation(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"orig"}`)
	path := "/api/v1/tasks/" + task.ID + "/status"
	tests := []struct {
		name, body string
		fields     []string
	}{
		{"invalid status", `{"status":"done"}`, []string{"status"}},
		{"missing status", `{}`, []string{"status"}},
		{"empty status", `{"status":""}`, []string{"status"}},
		{"malformed JSON", `{"status":`, []string{"body"}},
		{"empty body", ``, []string{"body"}},
		{"wrong type", `{"status":5}`, []string{"status"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidationError(t, do(r, http.MethodPatch, path, tt.body), tt.fields...)
		})
	}
	t.Run("invalid UUID", func(t *testing.T) {
		assertValidationError(t, do(r, http.MethodPatch, "/api/v1/tasks/xyz/status", `{"status":"completed"}`), "id")
	})
	t.Run("unknown UUID", func(t *testing.T) {
		assertNotFound(t, do(r, http.MethodPatch, "/api/v1/tasks/"+unknownUUID+"/status", `{"status":"completed"}`))
	})
}

func TestGetAndDeleteTaskIDValidation(t *testing.T) {
	r := newRouter()
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		t.Run(method+" invalid UUID", func(t *testing.T) {
			assertValidationError(t, do(r, method, "/api/v1/tasks/not-a-uuid", ""), "id")
		})
		t.Run(method+" unknown UUID", func(t *testing.T) {
			assertNotFound(t, do(r, method, "/api/v1/tasks/"+unknownUUID, ""))
		})
	}
}

func TestCommentEndpointsValidation(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"t"}`)
	base := "/api/v1/tasks/" + task.ID + "/comments"

	bodyTests := []struct {
		name, body string
		fields     []string
	}{
		{"missing author", `{"body":"b"}`, []string{"author"}},
		{"empty author", `{"author":"","body":"b"}`, []string{"author"}},
		{"101-char author", `{"author":"` + strings.Repeat("a", 101) + `","body":"b"}`, []string{"author"}},
		{"whitespace author", `{"author":"  ","body":"b"}`, []string{"author"}},
		{"missing body", `{"author":"a"}`, []string{"body"}},
		{"empty body field", `{"author":"a","body":""}`, []string{"body"}},
		{"5001-char body", `{"author":"a","body":"` + strings.Repeat("a", 5001) + `"}`, []string{"body"}},
		{"both missing", `{}`, []string{"author", "body"}},
		{"malformed JSON", `{"author":`, []string{"body"}},
		{"empty request body", ``, []string{"body"}},
	}
	for _, tt := range bodyTests {
		t.Run("add "+tt.name, func(t *testing.T) {
			assertValidationError(t, do(r, http.MethodPost, base, tt.body), tt.fields...)
		})
	}

	t.Run("add invalid task UUID", func(t *testing.T) {
		assertValidationError(t, do(r, http.MethodPost, "/api/v1/tasks/bad/comments", `{"author":"a","body":"b"}`), "id")
	})
	t.Run("add unknown task", func(t *testing.T) {
		assertNotFound(t, do(r, http.MethodPost, "/api/v1/tasks/"+unknownUUID+"/comments", `{"author":"a","body":"b"}`))
	})
	t.Run("list invalid task UUID", func(t *testing.T) {
		assertValidationError(t, do(r, http.MethodGet, "/api/v1/tasks/bad/comments", ""), "id")
	})
	t.Run("list unknown task", func(t *testing.T) {
		assertNotFound(t, do(r, http.MethodGet, "/api/v1/tasks/"+unknownUUID+"/comments", ""))
	})
	t.Run("delete invalid task UUID", func(t *testing.T) {
		assertValidationError(t, do(r, http.MethodDelete, "/api/v1/tasks/bad/comments/"+unknownUUID, ""), "id")
	})
	t.Run("delete invalid comment UUID", func(t *testing.T) {
		assertValidationError(t, do(r, http.MethodDelete, base+"/bad", ""), "commentId")
	})
	t.Run("delete both ids invalid reports task id first", func(t *testing.T) {
		assertValidationError(t, do(r, http.MethodDelete, "/api/v1/tasks/a/comments/b", ""), "id")
	})
	t.Run("delete unknown task", func(t *testing.T) {
		assertNotFound(t, do(r, http.MethodDelete, "/api/v1/tasks/"+unknownUUID+"/comments/"+unknownUUID, ""))
	})
	t.Run("delete unknown comment", func(t *testing.T) {
		assertNotFound(t, do(r, http.MethodDelete, base+"/"+unknownUUID, ""))
	})
}

// ---------- regression tests: valid requests ----------

func TestValidTaskLifecycle(t *testing.T) {
	r := newRouter()

	// create
	w := do(r, http.MethodPost, "/api/v1/tasks",
		`{"title":"Write tests","description":"d","priority":"high","tags":["go","test"],"assigned_to":"amy","due_date":"2030-01-02T03:04:05Z"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var task models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))
	assert.Equal(t, "/api/v1/tasks/"+task.ID, w.Header().Get("Location"))
	assert.Equal(t, "Write tests", task.Title)
	assert.Equal(t, models.TaskStatusPending, task.Status)
	assert.Equal(t, models.TaskPriorityHigh, task.Priority)
	assert.Equal(t, []string{"go", "test"}, task.Tags)
	require.NotNil(t, task.AssignedTo)
	assert.Equal(t, "amy", *task.AssignedTo)
	require.NotNil(t, task.DueDate)

	// get
	w = do(r, http.MethodGet, "/api/v1/tasks/"+task.ID, "")
	require.Equal(t, http.StatusOK, w.Code)
	var got models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, task.ID, got.ID)

	// put (partial)
	w = do(r, http.MethodPut, "/api/v1/tasks/"+task.ID, `{"title":"Renamed","priority":"low","status":"in_progress"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "Renamed", got.Title)
	assert.Equal(t, models.TaskPriorityLow, got.Priority)
	assert.Equal(t, models.TaskStatusInProgress, got.Status)
	assert.Equal(t, "d", got.Description)
	assert.Equal(t, []string{"go", "test"}, got.Tags)

	// patch status
	w = do(r, http.MethodPatch, "/api/v1/tasks/"+task.ID+"/status", `{"status":"completed"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, models.TaskStatusCompleted, got.Status)
	assert.NotNil(t, got.CompletedAt)

	// delete
	w = do(r, http.MethodDelete, "/api/v1/tasks/"+task.ID, "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())
	assertNotFound(t, do(r, http.MethodGet, "/api/v1/tasks/"+task.ID, ""))
	assertNotFound(t, do(r, http.MethodDelete, "/api/v1/tasks/"+task.ID, ""))
}

func TestCreateTaskBoundariesAccepted(t *testing.T) {
	r := newRouter()
	cases := map[string]string{
		"1-char title":    `{"title":"a"}`,
		"200-char title":  `{"title":"` + strings.Repeat("a", 200) + `"}`,
		"20 tags":         `{"title":"t","tags":` + tagsJSON(20, "a") + `}`,
		"50-char tag":     `{"title":"t","tags":["` + strings.Repeat("a", 50) + `"]}`,
		"all priorities":  `{"title":"t","priority":"critical"}`,
		"null tags":       `{"title":"t","tags":null}`,
		"5000-char descr": `{"title":"t","description":"` + strings.Repeat("a", 5000) + `"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			w := do(r, http.MethodPost, "/api/v1/tasks", body)
			assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		})
	}

	t.Run("defaults", func(t *testing.T) {
		task := createTask(t, r, `{"title":"d"}`)
		assert.Equal(t, models.TaskPriorityMedium, task.Priority)
		assert.Equal(t, []string{}, task.Tags)
	})
}

func TestValidListSearchStats(t *testing.T) {
	r := newRouter()
	createTask(t, r, `{"title":"Alpha unique","tags":["zeta"],"priority":"critical","assigned_to":"carl"}`)

	t.Run("list default", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks", "")
		require.Equal(t, http.StatusOK, w.Code)
		var res models.ListTasksResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		assert.Equal(t, 3, res.TotalCount)
		assert.Len(t, res.Tasks, 3)
	})
	t.Run("list with all valid params", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks?page_size=1&status=pending&sort_order=priority_desc&assigned_to=carl&tags=zeta", "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var res models.ListTasksResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Len(t, res.Tasks, 1)
		assert.Equal(t, "Alpha unique", res.Tasks[0].Title)
	})
	t.Run("list pagination", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks?page_size=1&sort_order=created_at_asc", "")
		require.Equal(t, http.StatusOK, w.Code)
		var res models.ListTasksResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Len(t, res.Tasks, 1)
		require.Equal(t, "1", res.NextPageToken)
		w = do(r, http.MethodGet, "/api/v1/tasks?page_size=1&sort_order=created_at_asc&page_token="+res.NextPageToken, "")
		require.Equal(t, http.StatusOK, w.Code)
	})
	t.Run("list page_size boundaries", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/tasks?page_size=1", "").Code)
		assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/tasks?page_size=100", "").Code)
	})
	t.Run("negative page_token does not crash", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/tasks?page_token=-1", "").Code)
	})
	t.Run("search", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks/search?q=UNIQUE&page_size=5", "")
		require.Equal(t, http.StatusOK, w.Code)
		var res models.SearchTasksResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		assert.Equal(t, 1, res.TotalCount)
		assert.Equal(t, "UNIQUE", res.Query)
		require.Len(t, res.Tasks, 1)
	})
	t.Run("search default page size", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/tasks/search?q=go", "").Code)
	})
	t.Run("stats", func(t *testing.T) {
		w := do(r, http.MethodGet, "/api/v1/tasks/stats", "")
		require.Equal(t, http.StatusOK, w.Code)
		var st models.TaskStats
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
		assert.Equal(t, 3, st.Total)
		assert.Equal(t, 3, st.ByStatus[models.TaskStatusPending])
		assert.Equal(t, 1, st.ByPriority[models.TaskPriorityCritical])
	})
}

func TestValidComments(t *testing.T) {
	r := newRouter()
	task := createTask(t, r, `{"title":"t"}`)
	base := "/api/v1/tasks/" + task.ID + "/comments"

	w := do(r, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, w.Code)
	var list models.ListCommentsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Equal(t, 0, list.Total)

	w = do(r, http.MethodPost, base, `{"author":"amy","body":"hello"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var c models.Comment
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &c))
	assert.Equal(t, task.ID, c.TaskID)
	assert.Equal(t, "amy", c.Author)
	assert.Equal(t, "hello", c.Body)

	// boundary lengths accepted
	w = do(r, http.MethodPost, base, `{"author":"`+strings.Repeat("a", 100)+`","body":"`+strings.Repeat("b", 5000)+`"}`)
	assert.Equal(t, http.StatusCreated, w.Code)

	w = do(r, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Equal(t, 2, list.Total)

	w = do(r, http.MethodDelete, base+"/"+c.ID, "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())

	w = do(r, http.MethodGet, base, "")
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Equal(t, 1, list.Total)

	assertNotFound(t, do(r, http.MethodDelete, base+"/"+c.ID, ""))
}

func TestToFieldErrorsFallbacks(t *testing.T) {
	got := toFieldErrors(assert.AnError)
	assert.Equal(t, []models.FieldError{{Field: "body", Message: "invalid request"}}, got)

	// type error without a field name falls back to "body"
	var v int
	err := json.Unmarshal([]byte(`"x"`), &v)
	got = toFieldErrors(err)
	require.Len(t, got, 1)
	assert.Equal(t, "body", got[0].Field)
}

func TestUnknownRoute(t *testing.T) {
	w := do(newRouter(), http.MethodGet, "/api/v1/nope", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}
