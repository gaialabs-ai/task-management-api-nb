package server

// Characterization tests for GET /api/v1/tasks. They pin what the code does
// today, including its quirks, so that a refactor can be checked against it.
// A failure here means behaviour changed, not necessarily that it got worse.
//
// NewTaskService seeds two tasks (priorities high and medium, no due date, tags
// go/rest/api and go/grpc/protobuf). Tests isolate their own tasks with the
// testTag filter unless they are about the seeds. The service iterates a map and
// sorts unstably, so order is asserted only where the sort keys are distinct.

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

const (
	tasksPath = "/api/v1/tasks"
	testTag   = "characterization"
)

// newTestRouter returns the real routes on a fresh, seeded service.
func newTestRouter() (*gin.Engine, *services.TaskService) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	svc := services.NewTaskService()
	NewHandler(svc).RegisterRoutes(router)
	return router, svc
}

// performRequest sends one request through the router. An empty body sends none.
func performRequest(router http.Handler, method, target, body string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func getTasks(router http.Handler, query url.Values) *httptest.ResponseRecorder {
	target := tasksPath
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	return performRequest(router, http.MethodGet, target, "")
}

// decodeTaskList requires a 200 and decodes the list response.
func decodeTaskList(t *testing.T, rec *httptest.ResponseRecorder) models.ListTasksResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body)
	}
	var resp models.ListTasksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode list response: %v; body: %s", err, rec.Body)
	}
	return resp
}

func getTaskList(t *testing.T, router http.Handler, query url.Values) models.ListTasksResponse {
	t.Helper()
	return decodeTaskList(t, getTasks(router, query))
}

// mustCreateTask creates a task through the service. The returned pointer is the
// stored task, so tests may set fields such as CreatedAt on it before requests.
func mustCreateTask(t *testing.T, svc *services.TaskService, req models.CreateTaskRequest) *models.Task {
	t.Helper()
	task, err := svc.CreateTask(req)
	if err != nil {
		t.Fatalf("create task %q: %v", req.Title, err)
	}
	return task
}

// createNumberedTasks creates testTag tasks titled task-001, task-002, ... whose
// CreatedAt values are distinct and ascend with the number.
func createNumberedTasks(t *testing.T, svc *services.TaskService, count int) []string {
	t.Helper()
	var titles []string
	for i := 1; i <= count; i++ {
		title := fmt.Sprintf("task-%03d", i)
		task := mustCreateTask(t, svc, models.CreateTaskRequest{Title: title, Tags: []string{testTag}})
		task.CreatedAt = testTime(i)
		titles = append(titles, title)
	}
	return titles
}

// testTime returns a fixed instant; a larger n is later.
func testTime(n int) time.Time {
	return time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Hour)
}

func timePtr(n int) *time.Time {
	v := testTime(n)
	return &v
}

func stringPtr(s string) *string { return &s }

func taskTitles(tasks []models.Task) []string {
	var titles []string
	for _, task := range tasks {
		titles = append(titles, task.Title)
	}
	return titles
}

// assertTitles checks titles in order.
func assertTitles(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("titles = %q, want %q", got, want)
	}
}

// assertSameTitles checks titles ignoring order.
func assertSameTitles(t *testing.T, got []string, want ...string) {
	t.Helper()
	gotSorted := append([]string(nil), got...)
	wantSorted := append([]string(nil), want...)
	sort.Strings(gotSorted)
	sort.Strings(wantSorted)
	assertTitles(t, gotSorted, wantSorted...)
}

// assertPage checks the pagination fields, including that next_page_token is
// left out of the JSON (not sent empty) when wantNext is "".
func assertPage(t *testing.T, router http.Handler, query url.Values, wantLen int, wantNext string, wantTotal int) models.ListTasksResponse {
	t.Helper()
	rec := getTasks(router, query)
	resp := decodeTaskList(t, rec)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &fields); err != nil {
		t.Fatalf("decode list fields: %v; body: %s", err, rec.Body)
	}
	if len(resp.Tasks) != wantLen {
		t.Errorf("GET %q: len(tasks) = %d, want %d", query.Encode(), len(resp.Tasks), wantLen)
	}
	if resp.NextPageToken != wantNext {
		t.Errorf("GET %q: next_page_token = %q, want %q", query.Encode(), resp.NextPageToken, wantNext)
	}
	if _, present := fields["next_page_token"]; present != (wantNext != "") {
		t.Errorf("GET %q: next_page_token present = %t, want %t", query.Encode(), present, wantNext != "")
	}
	if resp.TotalCount != wantTotal {
		t.Errorf("GET %q: total_count = %d, want %d", query.Encode(), resp.TotalCount, wantTotal)
	}
	return resp
}

func assertRawBody(t *testing.T, router http.Handler, query url.Values, want string) {
	t.Helper()
	rec := getTasks(router, query)
	if rec.Code != http.StatusOK {
		t.Errorf("GET %q: status = %d, want 200", query.Encode(), rec.Code)
	}
	if got := rec.Body.String(); got != want {
		t.Errorf("GET %q: body = %s, want %s", query.Encode(), got, want)
	}
}

func TestListTasksWithoutParametersReturnsSeedTasks(t *testing.T) {
	router, _ := newTestRouter()

	resp := assertPage(t, router, nil, 2, "", 2)

	assertSameTitles(t, taskTitles(resp.Tasks), "Implement Go REST API", "Add gRPC support")
}

func TestListTasksFilters(t *testing.T) {
	router, svc := newTestRouter()
	create := func(title string, status models.TaskStatus, assignee *string, tags ...string) {
		task := mustCreateTask(t, svc, models.CreateTaskRequest{Title: title, AssignedTo: assignee, Tags: tags})
		if status != models.TaskStatusPending {
			if _, err := svc.UpdateTaskStatus(task.ID, status); err != nil {
				t.Fatalf("set status of %q: %v", title, err)
			}
		}
	}
	alice, bob := stringPtr("alice"), stringPtr("bob")
	create("match", models.TaskStatusInProgress, alice, testTag, "red", "blue")
	create("other-status", models.TaskStatusCompleted, alice, testTag, "red", "blue")
	create("other-assignee", models.TaskStatusInProgress, bob, testTag, "red", "blue")
	create("unassigned", models.TaskStatusInProgress, nil, testTag, "red", "blue")
	create("red-only", models.TaskStatusInProgress, alice, testTag, "red")
	create("blue-only", models.TaskStatusPending, nil, testTag, "blue")

	tests := []struct {
		name  string
		query url.Values
		want  []string
	}{
		{
			name:  "status",
			query: url.Values{"status": {"in_progress"}},
			want:  []string{"match", "other-assignee", "unassigned", "red-only"},
		},
		{
			name:  "status includes seeds when they match",
			query: url.Values{"status": {"pending"}},
			want:  []string{"blue-only", "Implement Go REST API", "Add gRPC support"},
		},
		{
			name:  "assigned_to excludes unassigned tasks",
			query: url.Values{"assigned_to": {"alice"}},
			want:  []string{"match", "other-status", "red-only"},
		},
		{
			name:  "single tag",
			query: url.Values{"tags": {"red"}},
			want:  []string{"match", "other-status", "other-assignee", "unassigned", "red-only"},
		},
		{
			name:  "multiple tags must all be present",
			query: url.Values{"tags": {"red,blue"}},
			want:  []string{"match", "other-status", "other-assignee", "unassigned"},
		},
		{
			name:  "whitespace around each tag is trimmed",
			query: url.Values{"tags": {"  red , blue\t"}},
			want:  []string{"match", "other-status", "other-assignee", "unassigned"},
		},
		{
			name:  "seed tags",
			query: url.Values{"tags": {"go,grpc"}},
			want:  []string{"Add gRPC support"},
		},
		{
			name:  "all filters combined",
			query: url.Values{"status": {"in_progress"}, "assigned_to": {"alice"}, "tags": {"red,blue"}},
			want:  []string{"match"},
		},
		{name: "tags are case sensitive", query: url.Values{"tags": {"Red"}}},
		{name: "trailing comma requires an empty tag", query: url.Values{"tags": {"red,"}}},
		{name: "unknown status is not rejected", query: url.Values{"status": {"bogus"}}},
		{name: "unknown assignee", query: url.Values{"assigned_to": {"carol"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := getTaskList(t, router, tt.query)
			assertSameTitles(t, taskTitles(resp.Tasks), tt.want...)
			if resp.TotalCount != len(tt.want) {
				t.Errorf("total_count = %d, want %d", resp.TotalCount, len(tt.want))
			}
		})
	}
}

func TestListTasksSortByCreatedAt(t *testing.T) {
	router, svc := newTestRouter()
	// Creation order deliberately differs from CreatedAt order.
	for _, n := range []int{3, 1, 5, 2, 4} {
		task := mustCreateTask(t, svc, models.CreateTaskRequest{Title: fmt.Sprint(n), Tags: []string{testTag}})
		task.CreatedAt = testTime(n)
	}

	asc := getTaskList(t, router, url.Values{"tags": {testTag}, "sort_order": {"created_at_asc"}})
	assertTitles(t, taskTitles(asc.Tasks), "1", "2", "3", "4", "5")

	desc := getTaskList(t, router, url.Values{"tags": {testTag}, "sort_order": {"created_at_desc"}})
	assertTitles(t, taskTitles(desc.Tasks), "5", "4", "3", "2", "1")
}

func TestListTasksSortByDueDatePutsUndatedLast(t *testing.T) {
	router, svc := newTestRouter()
	create := func(title string, due *time.Time) {
		mustCreateTask(t, svc, models.CreateTaskRequest{Title: title, DueDate: due, Tags: []string{testTag}})
	}
	create("undated-a", nil)
	create("middle", timePtr(2))
	create("latest", timePtr(3))
	create("undated-b", nil)
	create("earliest", timePtr(1))

	tests := []struct {
		order string
		dated []string
	}{
		{order: "due_date_asc", dated: []string{"earliest", "middle", "latest"}},
		{order: "due_date_desc", dated: []string{"latest", "middle", "earliest"}},
	}
	for _, tt := range tests {
		t.Run(tt.order, func(t *testing.T) {
			resp := getTaskList(t, router, url.Values{"tags": {testTag}, "sort_order": {tt.order}})
			got := taskTitles(resp.Tasks)
			if len(got) != 5 {
				t.Fatalf("titles = %q, want 5 tasks", got)
			}
			assertTitles(t, got[:3], tt.dated...)
			assertSameTitles(t, got[3:], "undated-a", "undated-b")
		})
	}
}

func TestListTasksSortByPriority(t *testing.T) {
	router, svc := newTestRouter()
	create := func(title string, priority models.TaskPriority) {
		mustCreateTask(t, svc, models.CreateTaskRequest{Title: title, Priority: priority, Tags: []string{testTag}})
	}
	create("medium", models.TaskPriorityMedium)
	create("critical", models.TaskPriorityCritical)
	create("low", models.TaskPriorityLow)
	create("high", models.TaskPriorityHigh)
	create("defaulted", "") // stored as medium, so it ties with "medium"

	t.Run("priority_asc", func(t *testing.T) {
		resp := getTaskList(t, router, url.Values{"tags": {testTag}, "sort_order": {"priority_asc"}})
		got := taskTitles(resp.Tasks)
		if len(got) != 5 {
			t.Fatalf("titles = %q, want 5 tasks", got)
		}
		assertTitles(t, got[:1], "low")
		assertSameTitles(t, got[1:3], "medium", "defaulted")
		assertTitles(t, got[3:], "high", "critical")
	})

	t.Run("priority_desc", func(t *testing.T) {
		resp := getTaskList(t, router, url.Values{"tags": {testTag}, "sort_order": {"priority_desc"}})
		got := taskTitles(resp.Tasks)
		if len(got) != 5 {
			t.Fatalf("titles = %q, want 5 tasks", got)
		}
		assertTitles(t, got[:2], "critical", "high")
		assertSameTitles(t, got[2:4], "medium", "defaulted")
		assertTitles(t, got[4:], "low")
	})
}

func TestListTasksUnknownSortOrderIsNotRejected(t *testing.T) {
	router, svc := newTestRouter()
	titles := createNumberedTasks(t, svc, 3)

	resp := getTaskList(t, router, url.Values{"tags": {testTag}, "sort_order": {"bogus"}})

	assertSameTitles(t, taskTitles(resp.Tasks), titles...)
}

func TestListTasksDefaultPageSizeIs20(t *testing.T) {
	router, svc := newTestRouter()
	createNumberedTasks(t, svc, 25)

	// No sort_order: which tasks land on a page is random, so only counts are checked.
	assertPage(t, router, url.Values{"tags": {testTag}}, 20, "20", 25)
	assertPage(t, router, url.Values{"tags": {testTag}, "page_token": {"20"}}, 5, "", 25)
}

func TestListTasksPageTraversal(t *testing.T) {
	tests := []struct {
		name       string
		count      int
		pageSize   string
		wantLens   []int
		wantTokens []string
	}{
		{name: "partial last page", count: 5, pageSize: "2", wantLens: []int{2, 2, 1}, wantTokens: []string{"2", "4", ""}},
		{name: "full last page", count: 4, pageSize: "2", wantLens: []int{2, 2}, wantTokens: []string{"2", ""}},
		{name: "page size one", count: 3, pageSize: "1", wantLens: []int{1, 1, 1}, wantTokens: []string{"1", "2", ""}},
		{name: "page size equals total", count: 3, pageSize: "3", wantLens: []int{3}, wantTokens: []string{""}},
		{name: "maximum page size", count: 101, pageSize: "100", wantLens: []int{100, 1}, wantTokens: []string{"100", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, svc := newTestRouter()
			titles := createNumberedTasks(t, svc, tt.count)
			query := url.Values{"tags": {testTag}, "sort_order": {"created_at_asc"}, "page_size": {tt.pageSize}}

			var seen []string
			for page, wantLen := range tt.wantLens {
				resp := assertPage(t, router, query, wantLen, tt.wantTokens[page], tt.count)
				seen = append(seen, taskTitles(resp.Tasks)...)
				query.Set("page_token", resp.NextPageToken)
			}

			assertTitles(t, seen, titles...)
		})
	}
}

func TestListTasksPageTokenIsStartIndex(t *testing.T) {
	router, svc := newTestRouter()
	createNumberedTasks(t, svc, 5)

	// The token need not be a multiple of the page size.
	resp := assertPage(t, router, url.Values{
		"tags":       {testTag},
		"sort_order": {"created_at_asc"},
		"page_size":  {"2"},
		"page_token": {"3"},
	}, 2, "", 5)

	assertTitles(t, taskTitles(resp.Tasks), "task-004", "task-005")
}

func TestListTasksUnparsablePageTokenStartsAtFirstPage(t *testing.T) {
	router, svc := newTestRouter()
	createNumberedTasks(t, svc, 3)

	for _, token := range []string{"", "abc", "1.5", "2abc", " 2", "99999999999999999999", "-99999999999999999999"} {
		t.Run(strconv.Quote(token), func(t *testing.T) {
			resp := assertPage(t, router, url.Values{
				"tags":       {testTag},
				"sort_order": {"created_at_asc"},
				"page_size":  {"2"},
				"page_token": {token},
			}, 2, "2", 3)
			assertTitles(t, taskTitles(resp.Tasks), "task-001", "task-002")
		})
	}
}

func TestListTasksPageTokenPastEndReturnsNullTasks(t *testing.T) {
	router, svc := newTestRouter()
	createNumberedTasks(t, svc, 3)

	for _, token := range []string{"3", "4", "1000"} {
		t.Run(token, func(t *testing.T) {
			assertRawBody(t, router, url.Values{"tags": {testTag}, "page_token": {token}},
				`{"tasks":null,"total_count":3}`)
		})
	}
}

// startIndex+pageSize overflows int, so a next_page_token is returned even
// though the page is empty, and that token is negative.
func TestListTasksMaxIntPageTokenReturnsOverflowedNextToken(t *testing.T) {
	router, svc := newTestRouter()
	createNumberedTasks(t, svc, 3)

	assertRawBody(t, router,
		url.Values{"tags": {testTag}, "page_size": {"10"}, "page_token": {strconv.Itoa(math.MaxInt)}},
		fmt.Sprintf(`{"tasks":null,"next_page_token":"%d","total_count":3}`, math.MinInt+9))
}

func TestListTasksNoMatchesReturnsNullTasks(t *testing.T) {
	router, _ := newTestRouter()

	assertRawBody(t, router, url.Values{"tags": {"no-such-tag"}}, `{"tasks":null,"total_count":0}`)
}

// A page_size that is present is validated as given: the default of 20 applies
// only when the parameter is absent, so 0 and "" are rejected.
func TestListTasksInvalidPageSize(t *testing.T) {
	router, _ := newTestRouter()

	for _, pageSize := range []string{"0", "", "-1", "101", "abc"} {
		t.Run(strconv.Quote(pageSize), func(t *testing.T) {
			rec := getTasks(router, url.Values{"page_size": {pageSize}})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body: %s", rec.Code, rec.Body)
			}
			var resp models.ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode error response: %v; body: %s", err, rec.Body)
			}
			if resp.Error.Code != "VALIDATION_ERROR" {
				t.Errorf("error code = %q, want VALIDATION_ERROR", resp.Error.Code)
			}
		})
	}
}

// Current bug, pinned on purpose: every negative page_token panics while slicing,
// however many tasks match (none included), and gin.Recovery turns that into an
// empty 500.
func TestListTasksNegativePageTokenIsInternalServerError(t *testing.T) {
	// Recovery captures the writer when the router is built, so swap it first.
	originalWriter := gin.DefaultErrorWriter
	gin.DefaultErrorWriter = io.Discard
	t.Cleanup(func() { gin.DefaultErrorWriter = originalWriter })
	router, svc := newTestRouter()
	createNumberedTasks(t, svc, 3)

	tests := []struct {
		name  string
		query url.Values
	}{
		{name: "with matches", query: url.Values{"tags": {testTag}, "page_token": {"-5"}}},
		{name: "without matches", query: url.Values{"tags": {"no-such-tag"}, "page_token": {"-5"}}},
		{name: "end index also negative", query: url.Values{"tags": {testTag}, "page_token": {"-25"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getTasks(router, tt.query)
			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500; body: %s", rec.Code, rec.Body)
			}
			if rec.Body.Len() != 0 {
				t.Errorf("body = %s, want empty", rec.Body)
			}
		})
	}

	// The panic must not leave the service locked: a write still goes through.
	rec := performRequest(router, http.MethodPost, tasksPath, `{"title":"after-panic"}`)
	if rec.Code != http.StatusCreated {
		t.Errorf("POST after panic: status = %d, want 201; body: %s", rec.Code, rec.Body)
	}
}

// Tests for GET /api/v1/tasks/overdue and PATCH /api/v1/tasks/:id/assignee.
// Unlike the characterization tests above, these state the intended behaviour.
// testTime instants are in 2020, so as due dates they are well in the past.

const overduePath = tasksPath + "/overdue"

// futureTime is a due date well ahead of the wall clock.
func futureTime() *time.Time {
	v := time.Now().AddDate(10, 0, 0)
	return &v
}

func getOverdue(router http.Handler, query url.Values) *httptest.ResponseRecorder {
	target := overduePath
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	return performRequest(router, http.MethodGet, target, "")
}

func getOverdueList(t *testing.T, router http.Handler, query url.Values) models.ListTasksResponse {
	t.Helper()
	return decodeTaskList(t, getOverdue(router, query))
}

// createOverdueTasks creates testTag tasks titled task-001, task-002, ... whose
// due dates are past, distinct and ascend with the number. They are created in
// reverse, so that creation order is not due date order.
func createOverdueTasks(t *testing.T, svc *services.TaskService, count int) []string {
	t.Helper()
	titles := make([]string, count)
	for i := count; i >= 1; i-- {
		titles[i-1] = fmt.Sprintf("task-%03d", i)
		mustCreateTask(t, svc, models.CreateTaskRequest{Title: titles[i-1], DueDate: timePtr(i), Tags: []string{testTag}})
	}
	return titles
}

func decodeFields(t *testing.T, data []byte) map[string]json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("decode object: %v; body: %s", err, data)
	}
	return fields
}

func assertKeys(t *testing.T, fields map[string]json.RawMessage, want ...string) {
	t.Helper()
	var keys []string
	for key := range fields {
		keys = append(keys, key)
	}
	assertSameTitles(t, keys, want...)
}

// assertError checks the status and the ErrorResponse shape and code.
func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d; body: %s", rec.Code, status, rec.Body)
	}
	var resp models.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode error response: %v; body: %s", err, rec.Body)
	}
	if resp.Error.Code != code || resp.Error.Message == "" {
		t.Errorf("error = %+v, want code %q and a message", resp.Error, code)
	}
}

// decodeTask requires a 200 and decodes the task.
func decodeTask(t *testing.T, rec *httptest.ResponseRecorder) models.Task {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body)
	}
	var task models.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &task); err != nil {
		t.Fatalf("decode task: %v; body: %s", err, rec.Body)
	}
	return task
}

func patchAssignee(router http.Handler, id, body string) *httptest.ResponseRecorder {
	return performRequest(router, http.MethodPatch, tasksPath+"/"+id+"/assignee", body)
}

// assigneeBody is the JSON body {"assigned_to": value}, with value escaped.
func assigneeBody(t *testing.T, value string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"assigned_to": value})
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return string(body)
}

func assertAssignee(t *testing.T, task models.Task, want string) {
	t.Helper()
	if task.AssignedTo == nil {
		t.Errorf("assigned_to is unset, want %q", want)
	} else if *task.AssignedTo != want {
		t.Errorf("assigned_to = %q, want %q", *task.AssignedTo, want)
	}
}

func TestOverdueResponseShape(t *testing.T) {
	router, svc := newTestRouter()
	late := mustCreateTask(t, svc, models.CreateTaskRequest{
		Title:       "late",
		Description: "a late task",
		AssignedTo:  stringPtr("alice"),
		DueDate:     timePtr(1),
		Tags:        []string{testTag},
	})
	mustCreateTask(t, svc, models.CreateTaskRequest{Title: "upcoming", DueDate: futureTime()})

	rec := getOverdue(router, nil)
	resp := decodeTaskList(t, rec)
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	fields := decodeFields(t, rec.Body.Bytes())
	assertKeys(t, fields, "tasks", "total_count")
	if got := string(fields["total_count"]); got != "1" {
		t.Errorf("total_count = %s, want 1", got)
	}

	var rawTasks []json.RawMessage
	if err := json.Unmarshal(fields["tasks"], &rawTasks); err != nil || len(rawTasks) != 1 {
		t.Fatalf("tasks = %s (err %v), want an array of one task", fields["tasks"], err)
	}
	assertKeys(t, decodeFields(t, rawTasks[0]),
		"id", "title", "description", "status", "priority", "tags",
		"created_by", "assigned_to", "created_at", "updated_at", "due_date")
	got := resp.Tasks[0]
	if got.ID != late.ID || got.Title != "late" || got.Status != models.TaskStatusPending {
		t.Errorf("task = %+v, want the pending task %q", got, late.ID)
	}
	if got.DueDate == nil || !got.DueDate.Equal(testTime(1)) {
		t.Errorf("due_date = %v, want %v", got.DueDate, testTime(1))
	}
	assertAssignee(t, got, "alice")

	// With a further page, next_page_token is added as a string.
	mustCreateTask(t, svc, models.CreateTaskRequest{Title: "also late", DueDate: timePtr(2)})
	fields = decodeFields(t, getOverdue(router, url.Values{"page_size": {"1"}}).Body.Bytes())
	assertKeys(t, fields, "tasks", "total_count", "next_page_token")
	if got := string(fields["next_page_token"]); got != `"1"` {
		t.Errorf("next_page_token = %s, want \"1\"", got)
	}
}

func TestOverdueEmptyResultIsAnEmptyArray(t *testing.T) {
	assertBody := func(t *testing.T, router http.Handler, query url.Values, want string) {
		t.Helper()
		rec := getOverdue(router, query)
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("GET %q: status=%d body=%s, want 200 %s", query.Encode(), rec.Code, rec.Body, want)
		}
	}
	const none = `{"tasks":[],"total_count":0}`

	router, svc := newTestRouter()
	assertBody(t, router, nil, none) // only the undated seeds

	mustCreateTask(t, svc, models.CreateTaskRequest{Title: "upcoming", DueDate: futureTime()})
	done := mustCreateTask(t, svc, models.CreateTaskRequest{Title: "done", DueDate: timePtr(1)})
	if _, err := svc.UpdateTaskStatus(done.ID, models.TaskStatusCompleted); err != nil {
		t.Fatalf("complete task: %v", err)
	}
	assertBody(t, router, nil, none)

	mustCreateTask(t, svc, models.CreateTaskRequest{Title: "late", DueDate: timePtr(1)})
	assertBody(t, router, url.Values{"tags": {"no-such-tag"}}, none)
	assertBody(t, router, url.Values{"status": {"completed"}}, none)
	for _, token := range []string{"1", "1000", strconv.Itoa(math.MaxInt)} {
		assertBody(t, router, url.Values{"page_token": {token}}, `{"tasks":[],"total_count":1}`)
	}
}

func TestOverdueDefaultOrdering(t *testing.T) {
	router, svc := newTestRouter()
	var created []*models.Task
	// Many tasks share each due date, so ties are broken by ID or show up.
	for _, n := range []int{3, 1, 4, 2} {
		for i := 0; i < 6; i++ {
			created = append(created, mustCreateTask(t, svc, models.CreateTaskRequest{
				Title: fmt.Sprintf("due-%d-%d", n, i), DueDate: timePtr(n),
			}))
		}
	}
	sort.Slice(created, func(i, j int) bool {
		if !created[i].DueDate.Equal(*created[j].DueDate) {
			return created[i].DueDate.Before(*created[j].DueDate)
		}
		return created[i].ID < created[j].ID
	})
	var want []string
	for _, task := range created {
		want = append(want, task.Title)
	}

	for i := 0; i < 10; i++ {
		resp := getOverdueList(t, router, url.Values{"page_size": {"100"}})
		assertTitles(t, taskTitles(resp.Tasks), want...)
		if t.Failed() {
			return
		}
	}
}

func TestOverdueQueryFilters(t *testing.T) {
	router, svc := newTestRouter()
	create := func(title string, due *time.Time, status models.TaskStatus, priority models.TaskPriority, assignee *string, tags ...string) {
		task := mustCreateTask(t, svc, models.CreateTaskRequest{
			Title: title, DueDate: due, Priority: priority, AssignedTo: assignee, Tags: tags,
		})
		if _, err := svc.UpdateTaskStatus(task.ID, status); err != nil {
			t.Fatalf("set status of %q: %v", title, err)
		}
	}
	alice, bob := stringPtr("alice"), stringPtr("bob")
	create("first", timePtr(1), models.TaskStatusPending, models.TaskPriorityLow, alice, "red", "blue")
	create("second", timePtr(2), models.TaskStatusInProgress, models.TaskPriorityCritical, alice, "red")
	create("third", timePtr(3), models.TaskStatusOnHold, models.TaskPriorityMedium, bob, "red", "blue")
	create("fourth", timePtr(4), models.TaskStatusPending, models.TaskPriorityHigh, nil, "blue")
	create("done", timePtr(1), models.TaskStatusCompleted, models.TaskPriorityHigh, alice, "red", "blue")
	create("dropped", timePtr(1), models.TaskStatusCancelled, models.TaskPriorityHigh, alice, "red", "blue")
	create("upcoming", futureTime(), models.TaskStatusPending, models.TaskPriorityHigh, alice, "red", "blue")

	tests := []struct {
		name  string
		query url.Values
		want  []string
	}{
		{name: "none", want: []string{"first", "second", "third", "fourth"}},
		{name: "status", query: url.Values{"status": {"pending"}}, want: []string{"first", "fourth"}},
		{name: "completed status", query: url.Values{"status": {"completed"}}},
		{name: "cancelled status", query: url.Values{"status": {"cancelled"}}},
		{name: "assigned_to", query: url.Values{"assigned_to": {"alice"}}, want: []string{"first", "second"}},
		{name: "tags", query: url.Values{"tags": {"red, blue"}}, want: []string{"first", "third"}},
		{
			name:  "combined",
			query: url.Values{"status": {"in_progress"}, "assigned_to": {"alice"}, "tags": {"red"}},
			want:  []string{"second"},
		},
		{name: "due_date_desc", query: url.Values{"sort_order": {"due_date_desc"}}, want: []string{"fourth", "third", "second", "first"}},
		{name: "priority_desc", query: url.Values{"sort_order": {"priority_desc"}}, want: []string{"second", "fourth", "third", "first"}},
		{name: "created_at_asc", query: url.Values{"sort_order": {"created_at_asc"}}, want: []string{"first", "second", "third", "fourth"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := getOverdueList(t, router, tt.query)
			// created_at can tie on a coarse clock, so its order is not asserted.
			if tt.query.Get("sort_order") == "created_at_asc" {
				assertSameTitles(t, taskTitles(resp.Tasks), tt.want...)
			} else {
				assertTitles(t, taskTitles(resp.Tasks), tt.want...)
			}
			if resp.TotalCount != len(tt.want) {
				t.Errorf("total_count = %d, want %d", resp.TotalCount, len(tt.want))
			}
		})
	}
}

func TestOverduePagination(t *testing.T) {
	router, svc := newTestRouter()
	titles := createOverdueTasks(t, svc, 25)

	t.Run("traversal", func(t *testing.T) {
		query := url.Values{"page_size": {"10"}}
		var seen []string
		wantTokens := []string{"10", "20", ""}
		for page, wantLen := range []int{10, 10, 5} {
			resp := getOverdueList(t, router, query)
			if len(resp.Tasks) != wantLen || resp.NextPageToken != wantTokens[page] || resp.TotalCount != 25 {
				t.Fatalf("page %d: len=%d token=%q total=%d, want len=%d token=%q total=25",
					page, len(resp.Tasks), resp.NextPageToken, resp.TotalCount, wantLen, wantTokens[page])
			}
			seen = append(seen, taskTitles(resp.Tasks)...)
			query.Set("page_token", resp.NextPageToken)
		}
		assertTitles(t, seen, titles...)
	})

	t.Run("default page size is 20", func(t *testing.T) {
		resp := getOverdueList(t, router, nil)
		assertTitles(t, taskTitles(resp.Tasks), titles[:20]...)
		if resp.NextPageToken != "20" || resp.TotalCount != 25 {
			t.Errorf("token=%q total=%d, want token=\"20\" total=25", resp.NextPageToken, resp.TotalCount)
		}
	})

	t.Run("maximum page size", func(t *testing.T) {
		resp := getOverdueList(t, router, url.Values{"page_size": {"100"}})
		assertTitles(t, taskTitles(resp.Tasks), titles...)
		if resp.NextPageToken != "" {
			t.Errorf("next_page_token = %q, want none", resp.NextPageToken)
		}
	})
}

func TestOverdueInvalidPageSize(t *testing.T) {
	router, _ := newTestRouter()

	for _, pageSize := range []string{"101", "0", "-1", "abc", ""} {
		t.Run(strconv.Quote(pageSize), func(t *testing.T) {
			rec := getOverdue(router, url.Values{"page_size": {pageSize}})
			assertError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
}

// GET /tasks answers a negative token with 500; the overdue list must not.
func TestOverdueBadPageTokenStartsAtFirstPage(t *testing.T) {
	router, svc := newTestRouter()
	titles := createOverdueTasks(t, svc, 3)

	for _, token := range []string{"-1", "-5", "-25", strconv.Itoa(math.MinInt), "abc", "1.5"} {
		t.Run(token, func(t *testing.T) {
			resp := getOverdueList(t, router, url.Values{"page_size": {"2"}, "page_token": {token}})
			assertTitles(t, taskTitles(resp.Tasks), titles[:2]...)
			if resp.NextPageToken != "2" || resp.TotalCount != 3 {
				t.Errorf("token=%q total=%d, want token=\"2\" total=3", resp.NextPageToken, resp.TotalCount)
			}

			// The same with nothing to list.
			empty := getOverdueList(t, router, url.Values{"tags": {"no-such-tag"}, "page_token": {token}})
			if len(empty.Tasks) != 0 || empty.TotalCount != 0 {
				t.Errorf("no matches: len=%d total=%d, want 0 and 0", len(empty.Tasks), empty.TotalCount)
			}
		})
	}
}

func TestOverdueRouteAndItsNeighbours(t *testing.T) {
	router, svc := newTestRouter()
	late := mustCreateTask(t, svc, models.CreateTaskRequest{Title: "late", DueDate: timePtr(1)})
	get := func(target string) *httptest.ResponseRecorder {
		return performRequest(router, http.MethodGet, target, "")
	}

	t.Run("overdue is not captured by :id", func(t *testing.T) {
		rec := get(overduePath)
		assertTitles(t, taskTitles(decodeTaskList(t, rec).Tasks), "late")
		assertKeys(t, decodeFields(t, rec.Body.Bytes()), "tasks", "total_count")
	})

	t.Run("by id", func(t *testing.T) {
		if got := decodeTask(t, get(tasksPath+"/"+late.ID)); got.ID != late.ID || got.Title != "late" {
			t.Errorf("task = %+v, want %q", got, late.ID)
		}
	})

	t.Run("unknown id", func(t *testing.T) {
		assertError(t, get(tasksPath+"/00000000-0000-0000-0000-000000000000"), http.StatusNotFound, "NOT_FOUND")
	})

	t.Run("search", func(t *testing.T) {
		rec := get(tasksPath + "/search?q=grpc")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body)
		}
		var resp models.SearchTasksResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode search response: %v", err)
		}
		assertTitles(t, taskTitles(resp.Tasks), "Add gRPC support")
		if resp.TotalCount != 1 || resp.Query != "grpc" {
			t.Errorf("total=%d query=%q, want total=1 query=\"grpc\"", resp.TotalCount, resp.Query)
		}
		assertError(t, get(tasksPath+"/search"), http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("stats", func(t *testing.T) {
		rec := get(tasksPath + "/stats")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body)
		}
		assertKeys(t, decodeFields(t, rec.Body.Bytes()), "total", "by_status", "by_priority")
		var stats models.TaskStats
		if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
			t.Fatalf("decode stats: %v", err)
		}
		if stats.Total != 3 || stats.ByStatus[models.TaskStatusPending] != 3 || len(stats.ByStatus) != 5 || len(stats.ByPriority) != 4 {
			t.Errorf("stats = %+v, want 3 pending tasks, 5 statuses and 4 priorities", stats)
		}
	})
}

func TestAssigneeReturnsUpdatedTask(t *testing.T) {
	router, svc := newTestRouter()
	task := mustCreateTask(t, svc, models.CreateTaskRequest{
		Title: "handover", DueDate: timePtr(1), Tags: []string{testTag},
	})
	task.UpdatedAt = testTime(0)
	createdAt := task.CreatedAt
	start := time.Now().Truncate(0) // responses carry no monotonic reading

	got := decodeTask(t, patchAssignee(router, task.ID, `{"assigned_to":"alice"}`))

	assertAssignee(t, got, "alice")
	if got.UpdatedAt.Before(start) {
		t.Errorf("updated_at = %v, want it refreshed (not before %v)", got.UpdatedAt, start)
	}
	if got.ID != task.ID || got.Title != "handover" || got.Status != models.TaskStatusPending ||
		got.DueDate == nil || !got.DueDate.Equal(testTime(1)) || !got.CreatedAt.Equal(createdAt) {
		t.Errorf("task = %+v, want its other fields unchanged", got)
	}
	assertTitles(t, got.Tags, testTag)

	stored := decodeTask(t, performRequest(router, http.MethodGet, tasksPath+"/"+task.ID, ""))
	assertAssignee(t, stored, "alice")
	if !stored.UpdatedAt.Equal(got.UpdatedAt) {
		t.Errorf("stored updated_at = %v, want %v", stored.UpdatedAt, got.UpdatedAt)
	}
}

func TestAssigneeTrimsAndReassigns(t *testing.T) {
	router, svc := newTestRouter()
	task := mustCreateTask(t, svc, models.CreateTaskRequest{Title: "handover"})

	got := decodeTask(t, patchAssignee(router, task.ID, assigneeBody(t, " \t alice smith \r\n")))
	assertAssignee(t, got, "alice smith")

	got = decodeTask(t, patchAssignee(router, task.ID, assigneeBody(t, "bob")))
	assertAssignee(t, got, "bob")

	resp := getTaskList(t, router, url.Values{"assigned_to": {"bob"}})
	assertTitles(t, taskTitles(resp.Tasks), "handover")
	resp = getTaskList(t, router, url.Values{"assigned_to": {"alice smith"}})
	assertTitles(t, taskTitles(resp.Tasks))
}

func TestAssigneeInAnyStatus(t *testing.T) {
	router, svc := newTestRouter()

	for _, status := range []models.TaskStatus{
		models.TaskStatusPending, models.TaskStatusInProgress, models.TaskStatusCompleted,
		models.TaskStatusCancelled, models.TaskStatusOnHold,
	} {
		t.Run(string(status), func(t *testing.T) {
			task := mustCreateTask(t, svc, models.CreateTaskRequest{Title: string(status)})
			if _, err := svc.UpdateTaskStatus(task.ID, status); err != nil {
				t.Fatalf("set status: %v", err)
			}

			got := decodeTask(t, patchAssignee(router, task.ID, `{"assigned_to":"alice"}`))

			assertAssignee(t, got, "alice")
			if got.Status != status {
				t.Errorf("status = %q, want %q", got.Status, status)
			}
		})
	}
}

// The limit counts characters, not bytes.
func TestAssigneeAcceptsExactly100Characters(t *testing.T) {
	router, svc := newTestRouter()
	task := mustCreateTask(t, svc, models.CreateTaskRequest{Title: "handover"})

	for _, name := range []string{strings.Repeat("a", 100), strings.Repeat("é", 100)} {
		got := decodeTask(t, patchAssignee(router, task.ID, assigneeBody(t, name)))
		assertAssignee(t, got, name)
	}
}

func TestAssigneeRejectsInvalidBody(t *testing.T) {
	router, svc := newTestRouter()
	task := mustCreateTask(t, svc, models.CreateTaskRequest{Title: "handover", AssignedTo: stringPtr("original")})
	task.UpdatedAt = testTime(0)

	tests := []struct {
		name string
		body string
	}{
		{name: "empty body", body: ""},
		{name: "missing field", body: `{}`},
		{name: "other field only", body: `{"assignee":"alice"}`},
		{name: "null", body: `{"assigned_to":null}`},
		{name: "empty string", body: `{"assigned_to":""}`},
		{name: "spaces", body: `{"assigned_to":"   "}`},
		{name: "other whitespace", body: `{"assigned_to":"\t\r\n "}`},
		{name: "101 characters", body: assigneeBody(t, strings.Repeat("a", 101))},
		// 99 characters once trimmed, but the limit applies to the value as sent.
		{name: "padded past 100", body: assigneeBody(t, " "+strings.Repeat("a", 99)+" ")},
		{name: "truncated JSON", body: `{"assigned_to":`},
		{name: "not JSON", body: `alice`},
		{name: "number", body: `{"assigned_to":42}`},
		{name: "array", body: `{"assigned_to":["alice"]}`},
		{name: "object", body: `{"assigned_to":{"name":"alice"}}`},
		{name: "array body", body: `["alice"]`},
		{name: "string body", body: `"alice"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertError(t, patchAssignee(router, task.ID, tt.body), http.StatusBadRequest, "VALIDATION_ERROR")
			// The body is validated before the task is looked up.
			assertError(t, patchAssignee(router, "no-such-task", tt.body), http.StatusBadRequest, "VALIDATION_ERROR")

			stored := decodeTask(t, performRequest(router, http.MethodGet, tasksPath+"/"+task.ID, ""))
			assertAssignee(t, stored, "original")
			if !stored.UpdatedAt.Equal(testTime(0)) {
				t.Errorf("updated_at = %v, want it untouched", stored.UpdatedAt)
			}
		})
	}
}

func TestAssigneeUnknownTask(t *testing.T) {
	router, svc := newTestRouter()

	rec := patchAssignee(router, "00000000-0000-0000-0000-000000000000", `{"assigned_to":"alice"}`)

	assertError(t, rec, http.StatusNotFound, "NOT_FOUND")
	if total := svc.GetStats().Total; total != 2 {
		t.Errorf("tasks = %d, want the 2 seeds only", total)
	}
}

// PUT /tasks/:id keeps its lack of assignee validation.
func TestPutStillAcceptsValuesAssigneeRejects(t *testing.T) {
	router, svc := newTestRouter()
	task := mustCreateTask(t, svc, models.CreateTaskRequest{Title: "handover"})

	tests := []struct {
		name  string
		value string
	}{
		{name: "empty", value: ""},
		{name: "blank", value: "   "},
		{name: "101 characters", value: strings.Repeat("a", 101)},
		{name: "padded past 100", value: "  " + strings.Repeat("a", 99)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := assigneeBody(t, tt.value)
			assertError(t, patchAssignee(router, task.ID, body), http.StatusBadRequest, "VALIDATION_ERROR")

			got := decodeTask(t, performRequest(router, http.MethodPut, tasksPath+"/"+task.ID, body))
			assertAssignee(t, got, tt.value) // stored as sent, without trimming
		})
	}
}
