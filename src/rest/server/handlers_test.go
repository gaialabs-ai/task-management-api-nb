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

const unknownID = "11111111-1111-4111-8111-111111111111"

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

func newRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(services.NewTaskService()).RegisterRoutes(r)
	return r
}

func do(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != "" {
		rd = bytes.NewReader([]byte(body))
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// assertValidation checks a 400 VALIDATION_ERROR response and that the given fields are reported.
func assertValidation(t *testing.T, w *httptest.ResponseRecorder, wantFields ...string) errBody {
	t.Helper()
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	var b errBody
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &b), w.Body.String())
	assert.Equal(t, "VALIDATION_ERROR", b.Error.Code)
	assert.Equal(t, "Request validation failed", b.Error.Message)
	require.NotEmpty(t, b.Error.Details)
	var got []string
	for _, d := range b.Error.Details {
		assert.NotEmpty(t, d.Message)
		got = append(got, d.Field)
	}
	for _, f := range wantFields {
		assert.Contains(t, got, f)
	}
	return b
}

func assertNotFound(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	var b errBody
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &b))
	assert.Equal(t, "NOT_FOUND", b.Error.Code)
	assert.NotEmpty(t, b.Error.Message)
	assert.Empty(t, b.Error.Details)
}

func createTask(t *testing.T, r http.Handler, body string) models.Task {
	t.Helper()
	w := do(r, http.MethodPost, "/api/v1/tasks", body)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var task models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))
	return task
}

func TestHealth(t *testing.T) {
	w := do(newRouter(t), http.MethodGet, "/health", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"status":"healthy"`)
}

func TestListTasksValidation(t *testing.T) {
	r := newRouter(t)
	tests := []struct {
		name, query string
		fields      []string
	}{
		{"page_size 0", "page_size=0", []string{"page_size"}},
		{"page_size 101", "page_size=101", []string{"page_size"}},
		{"page_size negative", "page_size=-1", []string{"page_size"}},
		{"page_size non-numeric", "page_size=abc", []string{"body"}},
		{"bad status", "status=bogus", []string{"status"}},
		{"bad sort_order", "sort_order=bogus", []string{"sort_order"}},
		{"multiple", "page_size=0&status=x&sort_order=y", []string{"page_size", "status", "sort_order"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidation(t, do(r, http.MethodGet, "/api/v1/tasks?"+tt.query, ""), tt.fields...)
		})
	}
}

func TestListTasksSuccess(t *testing.T) {
	r := newRouter(t)
	tests := []struct {
		name, query string
		count       int
	}{
		{"no params", "", 2},
		{"page_size 1", "page_size=1", 1},
		{"page_size 100", "page_size=100", 2},
		{"status filter", "status=pending", 2},
		{"status no match", "status=completed", 0},
		{"sort", "sort_order=priority_desc", 2},
		{"tags", "tags=go,rest", 1},
		{"empty params", "status=&sort_order=", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(r, http.MethodGet, "/api/v1/tasks?"+tt.query, "")
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var res models.ListTasksResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
			assert.Len(t, res.Tasks, func() int {
				if tt.query == "page_size=1" {
					return 1
				}
				return tt.count
			}())
		})
	}
	w := do(r, http.MethodGet, "/api/v1/tasks?page_size=1", "")
	var res models.ListTasksResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	assert.Equal(t, 2, res.TotalCount)
	assert.Equal(t, "1", res.NextPageToken)
}

func TestSearchTasks(t *testing.T) {
	r := newRouter(t)
	tests := []struct {
		name, query string
		fields      []string
	}{
		{"missing q", "", []string{"q"}},
		{"empty q", "q=", []string{"q"}},
		{"blank q", "q=%20%20", []string{"q"}},
		{"page_size 0", "q=go&page_size=0", []string{"page_size"}},
		{"page_size 101", "q=go&page_size=101", []string{"page_size"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidation(t, do(r, http.MethodGet, "/api/v1/tasks/search?"+tt.query, ""), tt.fields...)
		})
	}

	w := do(r, http.MethodGet, "/api/v1/tasks/search?q=grpc&page_size=5", "")
	require.Equal(t, http.StatusOK, w.Code)
	var res models.SearchTasksResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	assert.Equal(t, "grpc", res.Query)
	assert.Equal(t, 1, res.TotalCount)
	require.Len(t, res.Tasks, 1)
}

func TestStatsUnaffected(t *testing.T) {
	w := do(newRouter(t), http.MethodGet, "/api/v1/tasks/stats", "")
	require.Equal(t, http.StatusOK, w.Code)
	var st models.TaskStats
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	assert.Equal(t, 2, st.Total)
}

func TestGetTask(t *testing.T) {
	r := newRouter(t)
	task := createTask(t, r, `{"title":"x"}`)

	w := do(r, http.MethodGet, "/api/v1/tasks/"+task.ID, "")
	require.Equal(t, http.StatusOK, w.Code)
	var got models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, task.ID, got.ID)

	assertValidation(t, do(r, http.MethodGet, "/api/v1/tasks/not-a-uuid", ""), "id")
	assertNotFound(t, do(r, http.MethodGet, "/api/v1/tasks/"+unknownID, ""))
}

func TestCreateTaskValidation(t *testing.T) {
	r := newRouter(t)
	tests := []struct {
		name, body string
		fields     []string
	}{
		{"malformed JSON", `{"title":`, []string{"body"}},
		{"not JSON", `nope`, []string{"body"}},
		{"empty object", `{}`, []string{"title"}},
		{"empty title", `{"title":""}`, []string{"title"}},
		{"whitespace title", `{"title":"   "}`, []string{"title"}},
		{"201 char title", `{"title":"` + strings.Repeat("a", 201) + `"}`, []string{"title"}},
		{"title wrong type", `{"title":5}`, []string{"title"}},
		{"bad priority", `{"title":"x","priority":"urgent"}`, []string{"priority"}},
		{"long description", `{"title":"x","description":"` + strings.Repeat("d", 5001) + `"}`, []string{"description"}},
		{"too many tags", `{"title":"x","tags":["` + strings.Repeat(`a","`, 20) + `a"]}`, []string{"tags"}},
		{"long tag", `{"title":"x","tags":["` + strings.Repeat("a", 51) + `"]}`, []string{"tags[0]"}},
		{"blank tag", `{"title":"x","tags":[" "]}`, []string{"tags[0]"}},
		{"zero due date", `{"title":"x","due_date":"0001-01-01T00:00:00Z"}`, []string{"due_date"}},
		{"multiple", `{"title":"","priority":"x"}`, []string{"title", "priority"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidation(t, do(r, http.MethodPost, "/api/v1/tasks", tt.body), tt.fields...)
		})
	}

	t.Run("empty body", func(t *testing.T) {
		b := assertValidation(t, do(r, http.MethodPost, "/api/v1/tasks", ""), "body")
		assert.Equal(t, "request body is required", b.Error.Details[0].Message)
	})
	t.Run("details use json names", func(t *testing.T) {
		b := assertValidation(t, do(r, http.MethodPost, "/api/v1/tasks", `{}`), "title")
		assert.Equal(t, 1, len(b.Error.Details))
		assert.Equal(t, "is required", b.Error.Details[0].Message)
	})
	t.Run("does not leak raw error", func(t *testing.T) {
		w := do(r, http.MethodPost, "/api/v1/tasks", `{}`)
		assert.NotContains(t, w.Body.String(), "Key:")
		assert.NotContains(t, w.Body.String(), "CreateTaskRequest")
	})
}

func TestCreateTaskSuccess(t *testing.T) {
	r := newRouter(t)
	w := do(r, http.MethodPost, "/api/v1/tasks", `{"title":"  My task ","description":"d","priority":"high","tags":["a","b"],"assigned_to":"bob","due_date":"2030-01-02T03:04:05Z"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var task models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))
	assert.Equal(t, "/api/v1/tasks/"+task.ID, w.Header().Get("Location"))
	assert.Equal(t, "  My task ", task.Title)
	assert.Equal(t, models.TaskPriorityHigh, task.Priority)
	assert.Equal(t, models.TaskStatusPending, task.Status)
	assert.Equal(t, []string{"a", "b"}, task.Tags)
	require.NotNil(t, task.AssignedTo)
	assert.Equal(t, "bob", *task.AssignedTo)
	require.NotNil(t, task.DueDate)

	t.Run("defaults", func(t *testing.T) {
		task := createTask(t, r, `{"title":"x"}`)
		assert.Equal(t, models.TaskPriorityMedium, task.Priority)
		assert.Equal(t, []string{}, task.Tags)
		assert.Nil(t, task.DueDate)
	})
	t.Run("boundaries", func(t *testing.T) {
		createTask(t, r, `{"title":"`+strings.Repeat("a", 200)+`"}`)
		createTask(t, r, `{"title":"a","tags":["`+strings.Repeat("a", 50)+`"]}`)
	})
	t.Run("then get", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, do(r, http.MethodGet, w.Header().Get("Location"), "").Code)
	})
}

func TestUpdateTask(t *testing.T) {
	r := newRouter(t)
	task := createTask(t, r, `{"title":"x"}`)
	path := "/api/v1/tasks/" + task.ID

	tests := []struct {
		name, body string
		fields     []string
	}{
		{"malformed JSON", `{`, []string{"body"}},
		{"empty title", `{"title":""}`, []string{"title"}},
		{"whitespace title", `{"title":"  "}`, []string{"title"}},
		{"201 title", `{"title":"` + strings.Repeat("a", 201) + `"}`, []string{"title"}},
		{"bad status", `{"status":"nope"}`, []string{"status"}},
		{"bad priority", `{"priority":"nope"}`, []string{"priority"}},
		{"bad tags", `{"tags":[""]}`, []string{"tags[0]"}},
		{"type error", `{"tags":"a"}`, []string{"tags"}},
		{"zero due", `{"due_date":"0001-01-01T00:00:00Z"}`, []string{"due_date"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertValidation(t, do(r, http.MethodPut, path, tt.body), tt.fields...)
		})
	}

	assertValidation(t, do(r, http.MethodPut, "/api/v1/tasks/bad-id", `{"title":"x"}`), "id")
	assertNotFound(t, do(r, http.MethodPut, "/api/v1/tasks/"+unknownID, `{"title":"x"}`))

	t.Run("success", func(t *testing.T) {
		w := do(r, http.MethodPut, path, `{"title":"new","status":"completed","priority":"low","tags":["z"]}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var got models.Task
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "new", got.Title)
		assert.Equal(t, models.TaskStatusCompleted, got.Status)
		assert.NotNil(t, got.CompletedAt)
		assert.Equal(t, models.TaskPriorityLow, got.Priority)
		assert.Equal(t, []string{"z"}, got.Tags)
	})
	t.Run("empty object is a no-op", func(t *testing.T) {
		w := do(r, http.MethodPut, path, `{}`)
		require.Equal(t, http.StatusOK, w.Code)
		var got models.Task
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "new", got.Title)
	})
}

func TestUpdateTaskStatus(t *testing.T) {
	r := newRouter(t)
	task := createTask(t, r, `{"title":"x"}`)
	path := "/api/v1/tasks/" + task.ID + "/status"

	assertValidation(t, do(r, http.MethodPatch, path, `{`), "body")
	assertValidation(t, do(r, http.MethodPatch, path, `{}`), "status")
	assertValidation(t, do(r, http.MethodPatch, path, `{"status":""}`), "status")
	assertValidation(t, do(r, http.MethodPatch, path, `{"status":"done"}`), "status")
	assertValidation(t, do(r, http.MethodPatch, path, `{"status":5}`), "status")
	assertValidation(t, do(r, http.MethodPatch, "/api/v1/tasks/xyz/status", `{"status":"pending"}`), "id")
	assertNotFound(t, do(r, http.MethodPatch, "/api/v1/tasks/"+unknownID+"/status", `{"status":"pending"}`))

	w := do(r, http.MethodPatch, path, `{"status":"completed"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, models.TaskStatusCompleted, got.Status)
	assert.NotNil(t, got.CompletedAt)
}

func TestDeleteTask(t *testing.T) {
	r := newRouter(t)
	task := createTask(t, r, `{"title":"x"}`)

	assertValidation(t, do(r, http.MethodDelete, "/api/v1/tasks/nope", ""), "id")
	assertNotFound(t, do(r, http.MethodDelete, "/api/v1/tasks/"+unknownID, ""))

	w := do(r, http.MethodDelete, "/api/v1/tasks/"+task.ID, "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())
	assertNotFound(t, do(r, http.MethodGet, "/api/v1/tasks/"+task.ID, ""))
	assertNotFound(t, do(r, http.MethodDelete, "/api/v1/tasks/"+task.ID, ""))
}

func TestComments(t *testing.T) {
	r := newRouter(t)
	task := createTask(t, r, `{"title":"x"}`)
	base := "/api/v1/tasks/" + task.ID + "/comments"

	t.Run("list empty", func(t *testing.T) {
		w := do(r, http.MethodGet, base, "")
		require.Equal(t, http.StatusOK, w.Code)
		var res models.ListCommentsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		assert.Equal(t, 0, res.Total)
	})

	addTests := []struct {
		name, body string
		fields     []string
	}{
		{"malformed", `{`, []string{"body"}},
		{"empty", `{}`, []string{"author", "body"}},
		{"blank author", `{"author":" ","body":"b"}`, []string{"author"}},
		{"blank body", `{"author":"a","body":"  "}`, []string{"body"}},
		{"author too long", `{"author":"` + strings.Repeat("a", 101) + `","body":"b"}`, []string{"author"}},
		{"body too long", `{"author":"a","body":"` + strings.Repeat("b", 5001) + `"}`, []string{"body"}},
		{"wrong type", `{"author":1,"body":"b"}`, []string{"author"}},
	}
	for _, tt := range addTests {
		t.Run("add "+tt.name, func(t *testing.T) {
			assertValidation(t, do(r, http.MethodPost, base, tt.body), tt.fields...)
		})
	}
	assertValidation(t, do(r, http.MethodPost, "/api/v1/tasks/bad/comments", `{"author":"a","body":"b"}`), "id")
	assertNotFound(t, do(r, http.MethodPost, "/api/v1/tasks/"+unknownID+"/comments", `{"author":"a","body":"b"}`))
	assertValidation(t, do(r, http.MethodGet, "/api/v1/tasks/bad/comments", ""), "id")
	assertNotFound(t, do(r, http.MethodGet, "/api/v1/tasks/"+unknownID+"/comments", ""))

	w := do(r, http.MethodPost, base, `{"author":"`+strings.Repeat("a", 100)+`","body":"`+strings.Repeat("b", 5000)+`"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var c models.Comment
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &c))
	assert.Equal(t, task.ID, c.TaskID)
	assert.NotEmpty(t, c.ID)

	w = do(r, http.MethodGet, base, "")
	var res models.ListCommentsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	assert.Equal(t, 1, res.Total)

	t.Run("delete", func(t *testing.T) {
		assertValidation(t, do(r, http.MethodDelete, "/api/v1/tasks/bad/comments/"+c.ID, ""), "id")
		b := assertValidation(t, do(r, http.MethodDelete, base+"/bad", ""), "commentId")
		assert.Equal(t, "commentId", b.Error.Details[0].Field)
		assertNotFound(t, do(r, http.MethodDelete, "/api/v1/tasks/"+unknownID+"/comments/"+c.ID, ""))
		assertNotFound(t, do(r, http.MethodDelete, base+"/"+unknownID, ""))

		w := do(r, http.MethodDelete, base+"/"+c.ID, "")
		assert.Equal(t, http.StatusNoContent, w.Code)
		assertNotFound(t, do(r, http.MethodDelete, base+"/"+c.ID, ""))
	})
}

func TestToFieldErrorsFallbacks(t *testing.T) {
	assert.Equal(t, "body", toFieldErrors(assert.AnError)[0].Field)
	assert.Equal(t, "invalid request body", toFieldErrors(assert.AnError)[0].Message)
	assert.Equal(t, models.ValidationErrors{{Field: "a", Message: "b"}}, toFieldErrors(models.ValidationErrors{{Field: "a", Message: "b"}}))
}

func TestRespondValidationErrorEmpty(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	respondValidationError(c, nil)
	assertValidation(t, w, "body")
}
