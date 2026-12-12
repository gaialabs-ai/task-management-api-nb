package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// doAs performs a request with optional extra headers.
func doAs(r http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func actor(name string) map[string]string { return map[string]string{"X-Actor": name} }

func auditEvents(t *testing.T, r http.Handler, path string) audit.ListResponse {
	t.Helper()
	w := do(r, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	return decodeBody[audit.ListResponse](t, w)
}

func eventsQuery(t *testing.T, r http.Handler, query string) audit.ListResponse {
	t.Helper()
	path := "/api/v1/audit-events"
	if query != "" {
		path += "?" + query
	}
	return auditEvents(t, r, path)
}

func historyQuery(t *testing.T, r http.Handler, id, query string) audit.ListResponse {
	t.Helper()
	path := "/api/v1/tasks/" + id + "/history"
	if query != "" {
		path += "?" + query
	}
	return auditEvents(t, r, path)
}

func actionsOf(events []audit.Event) []audit.Action {
	out := make([]audit.Action, 0, len(events))
	for _, e := range events {
		out = append(out, e.Action)
	}
	return out
}

// createAs creates a task as the given actor and returns its id.
func createAs(t *testing.T, r http.Handler, who, body string) string {
	t.Helper()
	w := doAs(r, http.MethodPost, "/api/v1/tasks", body, actor(who))
	require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())
	return createdID(t, w)
}

func createdID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var v struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &v))
	require.NotEmpty(t, v.ID)
	return v.ID
}

// ---------------------------------------------------------------------------
// Recording through the HTTP layer
// ---------------------------------------------------------------------------

func TestAuditAPI_SeedDataHasNoEvents(t *testing.T) {
	r := newRouter()
	resp := eventsQuery(t, r, "")
	assert.Empty(t, resp.Events)
	assert.NotNil(t, resp.Events)
	assert.Equal(t, 0, resp.TotalCount)
	assert.Empty(t, resp.NextPageToken)
}

func TestAuditAPI_FullLifecycleWithActorHeader(t *testing.T) {
	r := newRouter()
	id := createAs(t, r, "alice", `{"title":"audited","description":"d","priority":"high","tags":["x"]}`)

	w := doAs(r, http.MethodPut, "/api/v1/tasks/"+id, `{"title":"renamed","tags":["x","y"]}`, actor("bob"))
	require.Equal(t, http.StatusOK, w.Code)
	w = doAs(r, http.MethodPatch, "/api/v1/tasks/"+id+"/status", `{"status":"completed"}`, actor("carol"))
	require.Equal(t, http.StatusOK, w.Code)
	w = doAs(r, http.MethodDelete, "/api/v1/tasks/"+id, "", actor("dave"))
	require.Equal(t, http.StatusNoContent, w.Code)

	resp := eventsQuery(t, r, "")
	require.Len(t, resp.Events, 4)
	assert.Equal(t, 4, resp.TotalCount)
	assert.Equal(t, []audit.Action{audit.ActionTaskCreated, audit.ActionTaskUpdated, audit.ActionTaskStatusChanged, audit.ActionTaskDeleted}, actionsOf(resp.Events))
	for i, who := range []string{"alice", "bob", "carol", "dave"} {
		assert.Equal(t, who, resp.Events[i].Actor)
		assert.Equal(t, id, resp.Events[i].TaskID)
		assert.Equal(t, int64(i+1), resp.Events[i].Sequence)
		assert.NotEmpty(t, resp.Events[i].ID)
		assert.False(t, resp.Events[i].Timestamp.IsZero())
	}

	created := resp.Events[0]
	assert.Len(t, created.Changes, 8)
	for _, c := range created.Changes {
		assert.Nil(t, c.Old, c.Field)
	}

	updated := resp.Events[1]
	require.Len(t, updated.Changes, 2)
	assert.Equal(t, "title", updated.Changes[0].Field)
	assert.Equal(t, "audited", updated.Changes[0].Old)
	assert.Equal(t, "renamed", updated.Changes[0].New)
	assert.Equal(t, "tags", updated.Changes[1].Field)
	assert.Equal(t, []any{"x"}, updated.Changes[1].Old)
	assert.Equal(t, []any{"x", "y"}, updated.Changes[1].New)

	status := resp.Events[2]
	require.Len(t, status.Changes, 2)
	assert.Equal(t, "status", status.Changes[0].Field)
	assert.Equal(t, "pending", status.Changes[0].Old)
	assert.Equal(t, "completed", status.Changes[0].New)
	assert.Equal(t, "completed_at", status.Changes[1].Field)

	deleted := resp.Events[3]
	assert.Len(t, deleted.Changes, 8)
	for _, c := range deleted.Changes {
		assert.Nil(t, c.New, c.Field)
	}

	// Same sequence through the per-task history.
	hist := historyQuery(t, r, id, "")
	assert.Equal(t, resp.Events, hist.Events)
	assert.Equal(t, 4, hist.TotalCount)
}

func TestAuditAPI_DefaultActorIsAnonymous(t *testing.T) {
	r := newRouter()
	w := do(r, http.MethodPost, "/api/v1/tasks", `{"title":"no actor"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	resp := eventsQuery(t, r, "")
	require.Len(t, resp.Events, 1)
	assert.Equal(t, "anonymous", resp.Events[0].Actor)
}

func TestAuditAPI_ActorHeaderNormalization(t *testing.T) {
	r := newRouter()
	for _, h := range []string{"  padded  ", "   ", strings.Repeat("z", 129), "bad\x01actor"} {
		w := doAs(r, http.MethodPost, "/api/v1/tasks", `{"title":"t"}`, map[string]string{"X-Actor": h})
		require.Equal(t, http.StatusCreated, w.Code)
	}
	resp := eventsQuery(t, r, "")
	require.Len(t, resp.Events, 4)
	assert.Equal(t, "padded", resp.Events[0].Actor)
	assert.Equal(t, "anonymous", resp.Events[1].Actor)
	assert.Equal(t, "anonymous", resp.Events[2].Actor)
	assert.Equal(t, "anonymous", resp.Events[3].Actor)
}

func TestAuditAPI_RequestIDRecorded(t *testing.T) {
	r := newRouter()
	w := doAs(r, http.MethodPost, "/api/v1/tasks", `{"title":"t"}`, map[string]string{"X-Request-ID": "my-req-42", "X-Actor": "a"})
	require.Equal(t, http.StatusCreated, w.Code)
	id := createdID(t, w)

	// Without a supplied id the middleware generates one; it must be echoed
	// in the response header and recorded.
	w = doAs(r, http.MethodPatch, "/api/v1/tasks/"+id+"/status", `{"status":"in_progress"}`, nil)
	require.Equal(t, http.StatusOK, w.Code)
	generated := w.Header().Get("X-Request-ID")
	require.NotEmpty(t, generated)

	resp := historyQuery(t, r, id, "")
	require.Len(t, resp.Events, 2)
	assert.Equal(t, "my-req-42", resp.Events[0].RequestID)
	assert.Equal(t, generated, resp.Events[1].RequestID)
}

func TestAuditAPI_SeedTaskMutationsRecorded(t *testing.T) {
	r := newRouter()
	id := taskIDByTitle(t, r, seedTitle1)
	w := doAs(r, http.MethodDelete, "/api/v1/tasks/"+id, "", actor("alice"))
	require.Equal(t, http.StatusNoContent, w.Code)
	resp := historyQuery(t, r, id, "")
	require.Len(t, resp.Events, 1)
	assert.Equal(t, audit.ActionTaskDeleted, resp.Events[0].Action)
	assert.Equal(t, seedTitle1, resp.Events[0].Changes[0].Old)
}

func TestAuditAPI_FailedMutationsRecordNothing(t *testing.T) {
	r := newRouter()
	id := createAs(t, r, "alice", `{"title":"keep"}`)

	cases := []struct {
		name, method, path, body string
		status                   int
	}{
		{"create invalid priority", http.MethodPost, "/api/v1/tasks", `{"title":"x","priority":"urgent"}`, http.StatusBadRequest},
		{"create missing title", http.MethodPost, "/api/v1/tasks", `{}`, http.StatusBadRequest},
		{"update invalid status", http.MethodPut, "/api/v1/tasks/" + id, `{"title":"nope","status":"bogus"}`, http.StatusBadRequest},
		{"update invalid priority", http.MethodPut, "/api/v1/tasks/" + id, `{"title":"nope","priority":"urgent"}`, http.StatusBadRequest},
		{"update not found", http.MethodPut, "/api/v1/tasks/missing", `{"title":"x"}`, http.StatusNotFound},
		{"status invalid", http.MethodPatch, "/api/v1/tasks/" + id + "/status", `{"status":"bogus"}`, http.StatusBadRequest},
		{"status not found", http.MethodPatch, "/api/v1/tasks/missing/status", `{"status":"completed"}`, http.StatusNotFound},
		{"delete missing", http.MethodDelete, "/api/v1/tasks/missing", "", http.StatusNotFound},
	}
	for _, tc := range cases {
		w := doAs(r, tc.method, tc.path, tc.body, actor("mallory"))
		assert.Equal(t, tc.status, w.Code, tc.name)
	}

	resp := eventsQuery(t, r, "")
	require.Len(t, resp.Events, 1, "only the successful create")
	assert.Equal(t, 0, eventsQuery(t, r, "actor=mallory").TotalCount)
	assert.Equal(t, 0, historyQuery(t, r, "missing", "").TotalCount)

	// Failed update left the task untouched.
	w := do(r, http.MethodGet, "/api/v1/tasks/"+id, "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"title":"keep"`)
}

func TestAuditAPI_ReadsAndCommentsRecordNothing(t *testing.T) {
	r := newRouter()
	id := taskIDByTitle(t, r, seedTitle1)
	do(r, http.MethodGet, "/api/v1/tasks", "")
	do(r, http.MethodGet, "/api/v1/tasks/"+id, "")
	do(r, http.MethodGet, "/api/v1/tasks/search?q=go", "")
	do(r, http.MethodGet, "/api/v1/tasks/stats", "")
	assert.Equal(t, 0, eventsQuery(t, r, "").TotalCount)
}

// ---------------------------------------------------------------------------
// History endpoint
// ---------------------------------------------------------------------------

func TestAuditAPI_HistoryForDeletedTask(t *testing.T) {
	r := newRouter()
	id := createAs(t, r, "alice", `{"title":"short lived"}`)
	require.Equal(t, http.StatusNoContent, doAs(r, http.MethodDelete, "/api/v1/tasks/"+id, "", actor("bob")).Code)
	require.Equal(t, http.StatusNotFound, do(r, http.MethodGet, "/api/v1/tasks/"+id, "").Code)

	resp := historyQuery(t, r, id, "")
	assert.Equal(t, []audit.Action{audit.ActionTaskCreated, audit.ActionTaskDeleted}, actionsOf(resp.Events))
	assert.Equal(t, 2, resp.TotalCount)
}

func TestAuditAPI_HistoryForUnknownIDIsEmptyList(t *testing.T) {
	r := newRouter()
	w := do(r, http.MethodGet, "/api/v1/tasks/does-not-exist/history", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"events":[]`)
	resp := decodeBody[audit.ListResponse](t, w)
	assert.Empty(t, resp.Events)
	assert.Equal(t, 0, resp.TotalCount)
	assert.Empty(t, resp.NextPageToken)
}

func TestAuditAPI_HistoryIsolatedPerTask(t *testing.T) {
	r := newRouter()
	a := createAs(t, r, "alice", `{"title":"a"}`)
	b := createAs(t, r, "alice", `{"title":"b"}`)
	doAs(r, http.MethodPatch, "/api/v1/tasks/"+a+"/status", `{"status":"completed"}`, actor("bob"))

	assert.Equal(t, 2, historyQuery(t, r, a, "").TotalCount)
	assert.Equal(t, 1, historyQuery(t, r, b, "").TotalCount)
	assert.Equal(t, 3, eventsQuery(t, r, "").TotalCount)
}

func TestAuditAPI_HistoryPagination(t *testing.T) {
	r := newRouter()
	id := createAs(t, r, "alice", `{"title":"busy"}`)
	other := createAs(t, r, "alice", `{"title":"other"}`)
	for i := 0; i < 11; i++ {
		w := doAs(r, http.MethodPut, "/api/v1/tasks/"+id, fmt.Sprintf(`{"title":"v%d"}`, i), actor("bob"))
		require.Equal(t, http.StatusOK, w.Code)
		doAs(r, http.MethodPut, "/api/v1/tasks/"+other, fmt.Sprintf(`{"title":"o%d"}`, i), actor("bob"))
	}

	first := historyQuery(t, r, id, "page_size=5")
	require.Len(t, first.Events, 5)
	assert.Equal(t, 12, first.TotalCount)
	require.NotEmpty(t, first.NextPageToken)

	var all []audit.Event
	all = append(all, first.Events...)
	token := first.NextPageToken
	pages := 1
	for token != "" {
		page := historyQuery(t, r, id, "page_size=5&page_token="+url.QueryEscape(token))
		assert.Equal(t, 12, page.TotalCount)
		all = append(all, page.Events...)
		token = page.NextPageToken
		pages++
		require.Less(t, pages, 10)
	}
	assert.Equal(t, 3, pages)
	require.Len(t, all, 12)
	seen := map[string]bool{}
	for i, e := range all {
		assert.Equal(t, id, e.TaskID)
		assert.False(t, seen[e.ID], "duplicate event")
		seen[e.ID] = true
		if i > 0 {
			assert.Greater(t, e.Sequence, all[i-1].Sequence, "oldest first")
		}
	}
	assert.Equal(t, audit.ActionTaskCreated, all[0].Action)
}

func TestAuditAPI_DefaultAndMaxPageSize(t *testing.T) {
	r := newRouter()
	for i := 0; i < 25; i++ {
		createAs(t, r, "a", fmt.Sprintf(`{"title":"t%d"}`, i))
	}
	def := eventsQuery(t, r, "")
	assert.Len(t, def.Events, 20)
	assert.NotEmpty(t, def.NextPageToken)
	assert.Equal(t, 25, def.TotalCount)

	max := eventsQuery(t, r, "page_size=100")
	assert.Len(t, max.Events, 25)
	assert.Empty(t, max.NextPageToken)
}

func TestAuditAPI_GlobalPaginationWalksAllEvents(t *testing.T) {
	r := newRouter()
	for i := 0; i < 17; i++ {
		createAs(t, r, "a", fmt.Sprintf(`{"title":"t%d"}`, i))
	}
	var seqs []int64
	token := ""
	for i := 0; i < 20; i++ {
		q := "page_size=4"
		if token != "" {
			q += "&page_token=" + url.QueryEscape(token)
		}
		page := eventsQuery(t, r, q)
		for _, e := range page.Events {
			seqs = append(seqs, e.Sequence)
		}
		token = page.NextPageToken
		if token == "" {
			break
		}
	}
	require.Len(t, seqs, 17)
	for i, s := range seqs {
		assert.Equal(t, int64(i+1), s)
	}
}

// ---------------------------------------------------------------------------
// Filters
// ---------------------------------------------------------------------------

func filterFixture(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	r := newRouter()
	a := createAs(t, r, "alice", `{"title":"a"}`)
	b := createAs(t, r, "bob", `{"title":"b"}`)
	doAs(r, http.MethodPut, "/api/v1/tasks/"+a, `{"title":"a2"}`, actor("bob"))
	doAs(r, http.MethodPatch, "/api/v1/tasks/"+a+"/status", `{"status":"completed"}`, actor("alice"))
	doAs(r, http.MethodDelete, "/api/v1/tasks/"+b, "", actor("carol"))
	return r, a, b
}

func TestAuditAPI_FilterByAction(t *testing.T) {
	r, _, _ := filterFixture(t)
	tests := []struct {
		query string
		want  []audit.Action
	}{
		{"action=task.created", []audit.Action{audit.ActionTaskCreated, audit.ActionTaskCreated}},
		{"action=task.updated", []audit.Action{audit.ActionTaskUpdated}},
		{"action=task.status_changed", []audit.Action{audit.ActionTaskStatusChanged}},
		{"action=task.deleted", []audit.Action{audit.ActionTaskDeleted}},
		{"action=task.updated,task.deleted", []audit.Action{audit.ActionTaskUpdated, audit.ActionTaskDeleted}},
		{"action=task.updated%2Ctask.deleted", []audit.Action{audit.ActionTaskUpdated, audit.ActionTaskDeleted}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			resp := eventsQuery(t, r, tt.query)
			assert.Equal(t, tt.want, actionsOf(resp.Events))
			assert.Equal(t, len(tt.want), resp.TotalCount)
		})
	}
}

func TestAuditAPI_FilterByActor(t *testing.T) {
	r, _, _ := filterFixture(t)
	assert.Equal(t, 2, eventsQuery(t, r, "actor=alice").TotalCount)
	assert.Equal(t, 2, eventsQuery(t, r, "actor=bob").TotalCount)
	assert.Equal(t, 1, eventsQuery(t, r, "actor=carol").TotalCount)
	assert.Equal(t, 0, eventsQuery(t, r, "actor=nobody").TotalCount)
	assert.Equal(t, 0, eventsQuery(t, r, "actor=anonymous").TotalCount)
}

func TestAuditAPI_FilterByTaskID(t *testing.T) {
	r, a, b := filterFixture(t)
	resp := eventsQuery(t, r, "task_id="+a)
	assert.Equal(t, 3, resp.TotalCount)
	for _, e := range resp.Events {
		assert.Equal(t, a, e.TaskID)
	}
	assert.Equal(t, 2, eventsQuery(t, r, "task_id="+b).TotalCount)
	assert.Equal(t, 0, eventsQuery(t, r, "task_id=unknown").TotalCount)
}

func TestAuditAPI_FiltersCombine(t *testing.T) {
	r, a, _ := filterFixture(t)
	resp := eventsQuery(t, r, "task_id="+a+"&actor=bob&action=task.updated,task.created")
	require.Len(t, resp.Events, 1)
	assert.Equal(t, audit.ActionTaskUpdated, resp.Events[0].Action)

	// Filters also apply on the history endpoint and compose with pagination.
	h := historyQuery(t, r, a, "actor=alice&page_size=1")
	assert.Equal(t, 2, h.TotalCount)
	require.Len(t, h.Events, 1)
	require.NotEmpty(t, h.NextPageToken)
	h2 := historyQuery(t, r, a, "actor=alice&page_size=1&page_token="+url.QueryEscape(h.NextPageToken))
	require.Len(t, h2.Events, 1)
	assert.Empty(t, h2.NextPageToken)
	assert.Equal(t, audit.ActionTaskStatusChanged, h2.Events[0].Action)

	assert.Equal(t, 1, historyQuery(t, r, a, "action=task.status_changed").TotalCount)
}

func TestAuditAPI_FilterByTimestamp(t *testing.T) {
	r, _, _ := filterFixture(t)
	now := time.Now().UTC()
	past := now.Add(-time.Hour).Format(time.RFC3339)
	future := now.Add(time.Hour).Format(time.RFC3339)
	today := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	tomorrow := now.AddDate(0, 0, 1).Format("2006-01-02")

	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"after in past", "timestamp_after=" + url.QueryEscape(past), 5},
		{"after in future", "timestamp_after=" + url.QueryEscape(future), 0},
		{"before in future", "timestamp_before=" + url.QueryEscape(future), 5},
		{"before in past", "timestamp_before=" + url.QueryEscape(past), 0},
		{"rfc3339 range", "timestamp_after=" + url.QueryEscape(past) + "&timestamp_before=" + url.QueryEscape(future), 5},
		{"date-only upper bound covers today", "timestamp_before=" + today, 5},
		{"date-only range covering today", "timestamp_after=" + today + "&timestamp_before=" + today, 5},
		{"date range yesterday only", "timestamp_after=" + yesterday + "&timestamp_before=" + yesterday, 0},
		{"after tomorrow", "timestamp_after=" + tomorrow, 0},
		{"before yesterday", "timestamp_before=" + yesterday, 0},
		{"date-only after yesterday", "timestamp_after=" + yesterday, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, eventsQuery(t, r, tt.query).TotalCount)
		})
	}
}

func TestAuditAPI_TimestampBoundsAreInclusive(t *testing.T) {
	r := newRouter()
	id := createAs(t, r, "a", `{"title":"t"}`)
	ts := eventsQuery(t, r, "").Events[0].Timestamp
	exact := url.QueryEscape(ts.Format(time.RFC3339Nano))
	assert.Equal(t, 1, historyQuery(t, r, id, "timestamp_after="+exact).TotalCount)
	assert.Equal(t, 1, historyQuery(t, r, id, "timestamp_before="+exact).TotalCount)
	assert.Equal(t, 1, historyQuery(t, r, id, "timestamp_after="+exact+"&timestamp_before="+exact).TotalCount)
}

// ---------------------------------------------------------------------------
// Validation errors
// ---------------------------------------------------------------------------

func TestAuditAPI_ValidationErrors(t *testing.T) {
	r := newRouter()
	queries := []struct{ name, q string }{
		{"invalid action", "action=task.bogus"},
		{"invalid action in list", "action=task.created,bogus"},
		{"bad after", "timestamp_after=yesterday"},
		{"bad before", "timestamp_before=2024-13-45"},
		{"inverted range", "timestamp_after=2024-05-03&timestamp_before=2024-05-01"},
		{"bad page_token", "page_token=garbage"},
		{"page_size zero", "page_size=0"},
		{"page_size negative", "page_size=-1"},
		{"page_size too large", "page_size=101"},
		{"page_size not a number", "page_size=abc"},
	}
	for _, endpoint := range []string{"/api/v1/audit-events", "/api/v1/tasks/some-id/history"} {
		for _, tt := range queries {
			t.Run(endpoint+"/"+tt.name, func(t *testing.T) {
				w := do(r, http.MethodGet, endpoint+"?"+tt.q, "")
				requireError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
			})
		}
	}
}

func TestAuditAPI_ValidationErrorMessages(t *testing.T) {
	r := newRouter()
	e := requireError(t, do(r, http.MethodGet, "/api/v1/audit-events?action=nope", ""), http.StatusBadRequest, "VALIDATION_ERROR")
	assert.Contains(t, e.Error.Message, "invalid action")
	e = requireError(t, do(r, http.MethodGet, "/api/v1/audit-events?timestamp_after=zzz", ""), http.StatusBadRequest, "VALIDATION_ERROR")
	assert.Contains(t, e.Error.Message, "timestamp_after")
	e = requireError(t, do(r, http.MethodGet, "/api/v1/audit-events?page_token=garbage", ""), http.StatusBadRequest, "VALIDATION_ERROR")
	assert.Contains(t, e.Error.Message, "page_token")
}

func TestAuditAPI_TaskListTokenRejectedForAuditEvents(t *testing.T) {
	r := newRouter()
	page := listTasks(t, r, "page_size=1")
	require.NotEmpty(t, page.NextPageToken)
	w := do(r, http.MethodGet, "/api/v1/audit-events?page_token="+url.QueryEscape(page.NextPageToken), "")
	requireError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
}

func TestAuditAPI_BoundaryPageSizesAccepted(t *testing.T) {
	r := newRouter()
	assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/audit-events?page_size=1", "").Code)
	assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/audit-events?page_size=100", "").Code)
}

func TestAuditAPI_EndpointsAreReadOnly(t *testing.T) {
	r := newRouter()
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		w := do(r, m, "/api/v1/audit-events", "")
		assert.Equal(t, http.StatusNotFound, w.Code, m)
		w = do(r, m, "/api/v1/tasks/x/history", "")
		assert.NotEqual(t, http.StatusOK, w.Code, m)
	}
}

// ---------------------------------------------------------------------------
// Injected store
// ---------------------------------------------------------------------------

func TestAuditAPI_RouterUsesInjectedStore(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := audit.NewMemoryStore()
	r := server.NewRouter(services.NewTaskService(services.WithAuditStore(store)), slog.New(slog.NewTextHandler(io.Discard, nil)))
	createAs(t, r, "alice", `{"title":"t"}`)
	resp, err := store.List(audit.Filter{}, 10, "")
	require.NoError(t, err)
	require.Len(t, resp.Events, 1)
	assert.Equal(t, "alice", resp.Events[0].Actor)
}
