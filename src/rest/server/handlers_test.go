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
