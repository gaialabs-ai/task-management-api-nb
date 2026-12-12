package server

import (
	"net/http"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization tests: capture success payloads and paths that must not change.

const missingID = "11111111-1111-4111-8111-111111111111"

func TestCharacterization_Health(t *testing.T) {
	r, _ := newTestRouter()
	w := doRequest(r, http.MethodGet, "/health", "")
	require.Equal(t, http.StatusOK, w.Code)
	m := decode[map[string]any](t, w)
	assert.Equal(t, "healthy", m["status"])
	assert.Equal(t, "task-api-go", m["service"])
	assert.Equal(t, "1.1.0", m["version"])
	proc, ok := m["process"].(map[string]any)
	require.True(t, ok)
	for _, k := range []string{"owner", "hostname", "pid", "uptime", "go_version"} {
		assert.Contains(t, proc, k)
	}
}

func TestCharacterization_CORS(t *testing.T) {
	r, _ := newTestRouter()
	w := doRequest(r, http.MethodOptions, "/api/v1/tasks", "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))
}

func TestCharacterization_ListSeeded(t *testing.T) {
	r := NewRouter(services.NewTaskService())
	w := doRequest(r, http.MethodGet, "/api/v1/tasks", "")
	require.Equal(t, http.StatusOK, w.Code)
	resp := decode[models.ListTasksResponse](t, w)
	assert.Equal(t, 2, resp.TotalCount)
	assert.Len(t, resp.Tasks, 2)
}

func TestCharacterization_ListEmptyAndPagination(t *testing.T) {
	r, _ := newTestRouter()
	w := doRequest(r, http.MethodGet, "/api/v1/tasks", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"tasks":null,"total_count":0}`, w.Body.String())

	for _, title := range []string{"a", "b", "c"} {
		mustCreate(t, r, `{"title":"`+title+`"}`)
	}
	w = doRequest(r, http.MethodGet, "/api/v1/tasks?page_size=2", "")
	resp := decode[models.ListTasksResponse](t, w)
	assert.Len(t, resp.Tasks, 2)
	assert.Equal(t, "2", resp.NextPageToken)
	assert.Equal(t, 3, resp.TotalCount)

	w = doRequest(r, http.MethodGet, "/api/v1/tasks?page_size=2&page_token=2", "")
	resp = decode[models.ListTasksResponse](t, w)
	assert.Len(t, resp.Tasks, 1)
	assert.Empty(t, resp.NextPageToken)
}

func TestCharacterization_ListFilters(t *testing.T) {
	r, _ := newTestRouter()
	mustCreate(t, r, `{"title":"a","priority":"low","tags":["x","y"],"assigned_to":"bob"}`)
	mustCreate(t, r, `{"title":"b","priority":"high","tags":["x"]}`)

	resp := decode[models.ListTasksResponse](t, doRequest(r, http.MethodGet, "/api/v1/tasks?tags=x,y", ""))
	assert.Equal(t, 1, resp.TotalCount)
	resp = decode[models.ListTasksResponse](t, doRequest(r, http.MethodGet, "/api/v1/tasks?assigned_to=bob", ""))
	assert.Equal(t, 1, resp.TotalCount)
	resp = decode[models.ListTasksResponse](t, doRequest(r, http.MethodGet, "/api/v1/tasks?status=pending&sort_order=priority_desc", ""))
	require.Len(t, resp.Tasks, 2)
	assert.Equal(t, "b", resp.Tasks[0].Title)
	resp = decode[models.ListTasksResponse](t, doRequest(r, http.MethodGet, "/api/v1/tasks?status=completed", ""))
	assert.Equal(t, 0, resp.TotalCount)
}

func TestCharacterization_ListBadPageSize(t *testing.T) {
	r, _ := newTestRouter()
	for _, q := range []string{"page_size=0", "page_size=101", "page_size=abc"} {
		w := doRequest(r, http.MethodGet, "/api/v1/tasks?"+q, "")
		assert.Equal(t, http.StatusBadRequest, w.Code, q)
		assert.Equal(t, "VALIDATION_ERROR", decode[models.ErrorResponse](t, w).Error.Code)
	}
}

func TestCharacterization_CreateAndGet(t *testing.T) {
	r, _ := newTestRouter()
	w := doRequest(r, http.MethodPost, "/api/v1/tasks", `{"title":"Write","description":"d","priority":"high","tags":["t"],"assigned_to":"al","due_date":"2030-01-02T03:04:05Z"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	task := decode[models.Task](t, w)
	assert.Equal(t, "/api/v1/tasks/"+task.ID, w.Header().Get("Location"))
	assert.Equal(t, models.TaskStatusPending, task.Status)
	assert.Equal(t, models.TaskPriorityHigh, task.Priority)
	assert.Equal(t, "system", task.CreatedBy)
	assert.Equal(t, []string{"t"}, task.Tags)
	require.NotNil(t, task.DueDate)
	assert.Nil(t, task.CompletedAt)

	w = doRequest(r, http.MethodGet, "/api/v1/tasks/"+task.ID, "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, task.ID, decode[models.Task](t, w).ID)

	// defaults
	def := mustCreate(t, r, `{"title":"Plain"}`)
	assert.Equal(t, models.TaskPriorityMedium, def.Priority)
	assert.Equal(t, []string{}, def.Tags)
}

func TestCharacterization_GetNotFound(t *testing.T) {
	r, _ := newTestRouter()
	w := doRequest(r, http.MethodGet, "/api/v1/tasks/"+missingID, "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	e := decode[models.ErrorResponse](t, w)
	assert.Equal(t, "NOT_FOUND", e.Error.Code)
}

func TestCharacterization_CreateInvalid(t *testing.T) {
	r, _ := newTestRouter()
	for name, body := range map[string]string{
		"missing title":    `{}`,
		"malformed":        `{"title":`,
		"wrong type":       `{"title":123}`,
		"title too long":   `{"title":"` + repeat("a", 201) + `"}`,
		"invalid priority": `{"title":"x","priority":"urgent"}`,
	} {
		w := doRequest(r, http.MethodPost, "/api/v1/tasks", body)
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
		assert.Equal(t, "VALIDATION_ERROR", decode[models.ErrorResponse](t, w).Error.Code, name)
	}
}

func TestCharacterization_Update(t *testing.T) {
	r, _ := newTestRouter()
	task := mustCreate(t, r, `{"title":"Old"}`)

	w := doRequest(r, http.MethodPut, "/api/v1/tasks/"+task.ID, `{"title":"New","description":"dd","status":"completed","priority":"critical","tags":["q"],"assigned_to":"z","due_date":"2031-01-01T00:00:00Z"}`)
	require.Equal(t, http.StatusOK, w.Code)
	u := decode[models.Task](t, w)
	assert.Equal(t, "New", u.Title)
	assert.Equal(t, models.TaskStatusCompleted, u.Status)
	assert.NotNil(t, u.CompletedAt)
	assert.Equal(t, models.TaskPriorityCritical, u.Priority)

	w = doRequest(r, http.MethodPut, "/api/v1/tasks/"+missingID, `{"title":"x"}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "NOT_FOUND", decode[models.ErrorResponse](t, w).Error.Code)

	for _, body := range []string{`{"status":"bogus"}`, `{"priority":"bogus"}`} {
		w = doRequest(r, http.MethodPut, "/api/v1/tasks/"+task.ID, body)
		assert.Equal(t, http.StatusBadRequest, w.Code, body)
		assert.Equal(t, "VALIDATION_ERROR", decode[models.ErrorResponse](t, w).Error.Code)
	}
	w = doRequest(r, http.MethodPut, "/api/v1/tasks/"+task.ID, `{bad`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCharacterization_PatchStatus(t *testing.T) {
	r, _ := newTestRouter()
	task := mustCreate(t, r, `{"title":"T"}`)

	w := doRequest(r, http.MethodPatch, "/api/v1/tasks/"+task.ID+"/status", `{"status":"completed"}`)
	require.Equal(t, http.StatusOK, w.Code)
	u := decode[models.Task](t, w)
	assert.Equal(t, models.TaskStatusCompleted, u.Status)
	assert.NotNil(t, u.CompletedAt)

	w = doRequest(r, http.MethodPatch, "/api/v1/tasks/"+task.ID+"/status", `{"status":"nope"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, "VALIDATION_ERROR", decode[models.ErrorResponse](t, w).Error.Code)

	w = doRequest(r, http.MethodPatch, "/api/v1/tasks/"+task.ID+"/status", `{}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = doRequest(r, http.MethodPatch, "/api/v1/tasks/"+missingID+"/status", `{"status":"pending"}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestCharacterization_Delete(t *testing.T) {
	r, _ := newTestRouter()
	task := mustCreate(t, r, `{"title":"T"}`)
	w := doRequest(r, http.MethodDelete, "/api/v1/tasks/"+task.ID, "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, w.Body.String())
	w = doRequest(r, http.MethodDelete, "/api/v1/tasks/"+task.ID, "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestCharacterization_StatsAndSearch(t *testing.T) {
	r, _ := newTestRouter()
	mustCreate(t, r, `{"title":"Alpha thing","priority":"low"}`)
	mustCreate(t, r, `{"title":"Beta","description":"has alpha","tags":["zed"]}`)

	w := doRequest(r, http.MethodGet, "/api/v1/tasks/stats", "")
	require.Equal(t, http.StatusOK, w.Code)
	st := decode[models.TaskStats](t, w)
	assert.Equal(t, 2, st.Total)
	assert.Equal(t, 2, st.ByStatus[models.TaskStatusPending])
	assert.Equal(t, 0, st.ByStatus[models.TaskStatusOnHold])
	assert.Equal(t, 1, st.ByPriority[models.TaskPriorityLow])

	w = doRequest(r, http.MethodGet, "/api/v1/tasks/search?q=ALPHA", "")
	require.Equal(t, http.StatusOK, w.Code)
	sr := decode[models.SearchTasksResponse](t, w)
	assert.Equal(t, 2, sr.TotalCount)
	assert.Equal(t, "ALPHA", sr.Query)
	assert.Equal(t, "Alpha thing", sr.Tasks[0].Title)

	w = doRequest(r, http.MethodGet, "/api/v1/tasks/search", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, "VALIDATION_ERROR", decode[models.ErrorResponse](t, w).Error.Code)
	w = doRequest(r, http.MethodGet, "/api/v1/tasks/search?q=a&page_size=101", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCharacterization_Comments(t *testing.T) {
	r, _ := newTestRouter()
	task := mustCreate(t, r, `{"title":"T"}`)
	base := "/api/v1/tasks/" + task.ID + "/comments"

	w := doRequest(r, http.MethodGet, base, "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"comments":[],"total":0}`, w.Body.String())

	w = doRequest(r, http.MethodPost, base, `{"author":"me","body":"hi"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	c := decode[models.Comment](t, w)
	assert.Equal(t, task.ID, c.TaskID)
	assert.Equal(t, "me", c.Author)

	cl := decode[models.ListCommentsResponse](t, doRequest(r, http.MethodGet, base, ""))
	assert.Equal(t, 1, cl.Total)

	for _, body := range []string{`{}`, `{"author":"a"}`, `{"author":"a","body":1}`, `{`} {
		w = doRequest(r, http.MethodPost, base, body)
		assert.Equal(t, http.StatusBadRequest, w.Code, body)
	}

	assert.Equal(t, http.StatusNoContent, doRequest(r, http.MethodDelete, base+"/"+c.ID, "").Code)
	w = doRequest(r, http.MethodDelete, base+"/"+c.ID, "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "NOT_FOUND", decode[models.ErrorResponse](t, w).Error.Code)

	missing := "/api/v1/tasks/" + missingID + "/comments"
	assert.Equal(t, http.StatusNotFound, doRequest(r, http.MethodGet, missing, "").Code)
	assert.Equal(t, http.StatusNotFound, doRequest(r, http.MethodPost, missing, `{"author":"a","body":"b"}`).Code)
	assert.Equal(t, http.StatusNotFound, doRequest(r, http.MethodDelete, missing+"/"+missingID, "").Code)
}
