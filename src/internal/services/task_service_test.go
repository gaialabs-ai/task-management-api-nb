package services

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

func newEmptyService() *TaskService {
	return &TaskService{tasks: make(map[string]*models.Task)}
}

func TestListTasksClampsPageSize(t *testing.T) {
	s := newEmptyService()
	for i := 0; i < 105; i++ {
		if _, err := s.CreateTask(models.CreateTaskRequest{Title: fmt.Sprintf("task %d", i)}); err != nil {
			t.Fatalf("CreateTask: %v", err)
		}
	}

	cases := []struct {
		pageSize  int
		wantLen   int
		wantToken string
	}{
		{pageSize: -1, wantLen: 20, wantToken: "20"},
		{pageSize: 0, wantLen: 20, wantToken: "20"},
		{pageSize: 100, wantLen: 100, wantToken: "100"},
		{pageSize: 101, wantLen: 100, wantToken: "100"},
	}
	for _, tc := range cases {
		resp, err := s.ListTasks(models.ListTasksQuery{PageSize: tc.pageSize})
		if err != nil {
			t.Fatalf("ListTasks(page_size=%d): %v", tc.pageSize, err)
		}
		if len(resp.Tasks) != tc.wantLen || resp.NextPageToken != tc.wantToken || resp.TotalCount != 105 {
			t.Errorf("ListTasks(page_size=%d): len=%d token=%q total=%d, want len=%d token=%q total=105",
				tc.pageSize, len(resp.Tasks), resp.NextPageToken, resp.TotalCount, tc.wantLen, tc.wantToken)
		}
	}
}

// overdueNow is the fixed "now" passed to the functions that take the time.
var overdueNow = time.Date(2030, time.June, 15, 12, 0, 0, 0, time.UTC)

var allStatuses = []models.TaskStatus{
	models.TaskStatusPending,
	models.TaskStatusInProgress,
	models.TaskStatusCompleted,
	models.TaskStatusCancelled,
	models.TaskStatusOnHold,
}

// allSortOrders is the default, every known sort order and an unrecognised one.
var allSortOrders = []models.SortOrder{
	"",
	models.SortOrderCreatedAtAsc,
	models.SortOrderCreatedAtDesc,
	models.SortOrderDueDateAsc,
	models.SortOrderDueDateDesc,
	models.SortOrderPriorityAsc,
	models.SortOrderPriorityDesc,
	"bogus",
}

// dueIn returns a due date offset from overdueNow; a negative offset is overdue.
func dueIn(offset time.Duration) *time.Time {
	due := overdueNow.Add(offset)
	return &due
}

// putTask stores a task under a chosen ID, so that tie-breaking by ID can be
// asserted. An empty status means pending.
func putTask(s *TaskService, task models.Task) *models.Task {
	if task.Status == "" {
		task.Status = models.TaskStatusPending
	}
	s.tasks[task.ID] = &task
	return &task
}

func listOverdue(t *testing.T, s *TaskService, query models.ListTasksQuery) *models.ListTasksResponse {
	t.Helper()
	resp, err := s.listOverdueTasks(query, overdueNow)
	if err != nil {
		t.Fatalf("listOverdueTasks(%+v): %v", query, err)
	}
	return resp
}

func taskIDs(tasks []models.Task) []string {
	var ids []string
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	return ids
}

func assertIDs(t *testing.T, got []models.Task, want ...string) {
	t.Helper()
	if ids := taskIDs(got); !slices.Equal(ids, want) {
		t.Errorf("task IDs = %q, want %q", ids, want)
	}
}

// assertEmptyPage requires an empty but non-nil page with no next page.
func assertEmptyPage(t *testing.T, resp *models.ListTasksResponse, wantTotal int) {
	t.Helper()
	if resp.Tasks == nil {
		t.Error("tasks is a nil slice, want an empty non-nil slice")
	}
	if len(resp.Tasks) != 0 || resp.NextPageToken != "" || resp.TotalCount != wantTotal {
		t.Errorf("len=%d token=%q total=%d, want len=0 token=\"\" total=%d",
			len(resp.Tasks), resp.NextPageToken, resp.TotalCount, wantTotal)
	}
}

func TestIsOverdueByDueDateAndStatus(t *testing.T) {
	const year = 365 * 24 * time.Hour
	dueDates := []struct {
		name string
		due  *time.Time
		past bool
	}{
		{name: "no due date", due: nil, past: false},
		{name: "long past", due: dueIn(-year), past: true},
		{name: "one nanosecond ago", due: dueIn(-time.Nanosecond), past: true},
		{name: "exactly now", due: dueIn(0), past: false},
		{name: "one nanosecond ahead", due: dueIn(time.Nanosecond), past: false},
		{name: "far future", due: dueIn(year), past: false},
	}
	statuses := []struct {
		status models.TaskStatus
		open   bool
	}{
		{status: models.TaskStatusPending, open: true},
		{status: models.TaskStatusInProgress, open: true},
		{status: models.TaskStatusCompleted, open: false},
		{status: models.TaskStatusCancelled, open: false},
		{status: models.TaskStatusOnHold, open: true},
	}
	for _, st := range statuses {
		for _, d := range dueDates {
			t.Run(string(st.status)+"/"+d.name, func(t *testing.T) {
				s := newEmptyService()
				task := putTask(s, models.Task{ID: "task", Status: st.status, DueDate: d.due})
				want := st.open && d.past

				if got := isOverdue(task, overdueNow); got != want {
					t.Errorf("isOverdue = %t, want %t", got, want)
				}
				wantCount := 0
				if want {
					wantCount = 1
				}
				resp := listOverdue(t, s, models.ListTasksQuery{})
				if len(resp.Tasks) != wantCount || resp.TotalCount != wantCount {
					t.Errorf("listed len=%d total=%d, want %d", len(resp.Tasks), resp.TotalCount, wantCount)
				}
			})
		}
	}
}

func TestOverdueComparesInstantsAcrossTimeZones(t *testing.T) {
	parse := func(t *testing.T, value string) time.Time {
		t.Helper()
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			t.Fatalf("parse %q: %v", value, err)
		}
		return parsed
	}
	tests := []struct {
		name string
		due  string
		now  string
		want bool
	}{
		{name: "past instant with later wall clock", due: "2030-06-15T13:00:00+02:00", now: "2030-06-15T12:00:00Z", want: true},
		{name: "future instant with earlier wall clock", due: "2030-06-15T11:00:00-02:00", now: "2030-06-15T12:00:00Z", want: false},
		{name: "same instant east of UTC", due: "2030-06-15T14:00:00+02:00", now: "2030-06-15T12:00:00Z", want: false},
		{name: "same instant west of UTC", due: "2030-06-15T07:00:00-05:00", now: "2030-06-15T12:00:00Z", want: false},
		{name: "now has an offset, due is past", due: "2030-06-15T11:59:59Z", now: "2030-06-15T14:00:00+02:00", want: true},
		{name: "now has an offset, due is ahead", due: "2030-06-15T12:00:01Z", now: "2030-06-15T07:00:00-05:00", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			due, now := parse(t, tt.due), parse(t, tt.now)
			s := newEmptyService()
			task := putTask(s, models.Task{ID: "task", DueDate: &due})

			if got := isOverdue(task, now); got != tt.want {
				t.Errorf("isOverdue(due %s, now %s) = %t, want %t", tt.due, tt.now, got, tt.want)
			}
			resp, err := s.listOverdueTasks(models.ListTasksQuery{}, now)
			if err != nil {
				t.Fatalf("listOverdueTasks: %v", err)
			}
			if got := resp.TotalCount == 1; got != tt.want {
				t.Errorf("listed(due %s, now %s) = %t, want %t", tt.due, tt.now, got, tt.want)
			}
		})
	}
}

func TestOverdueDoesNotConsultCompletedAt(t *testing.T) {
	tests := []struct {
		name        string
		status      models.TaskStatus
		due         *time.Time
		completedAt *time.Time
		want        bool
	}{
		{name: "pending with completed_at", status: models.TaskStatusPending, due: dueIn(-time.Hour), completedAt: dueIn(-time.Minute), want: true},
		{name: "in_progress with completed_at", status: models.TaskStatusInProgress, due: dueIn(-time.Hour), completedAt: dueIn(-2 * time.Hour), want: true},
		{name: "on_hold with completed_at", status: models.TaskStatusOnHold, due: dueIn(-time.Hour), completedAt: dueIn(-time.Minute), want: true},
		{name: "completed without completed_at", status: models.TaskStatusCompleted, due: dueIn(-time.Hour), want: false},
		{name: "cancelled without completed_at", status: models.TaskStatusCancelled, due: dueIn(-time.Hour), want: false},
		{name: "not yet due with completed_at", status: models.TaskStatusPending, due: dueIn(time.Hour), completedAt: dueIn(-time.Minute), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task := &models.Task{Status: tt.status, DueDate: tt.due, CompletedAt: tt.completedAt}
			if got := isOverdue(task, overdueNow); got != tt.want {
				t.Errorf("isOverdue = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestReopenedTaskIsOverdueAgain(t *testing.T) {
	for _, reopenAs := range []models.TaskStatus{
		models.TaskStatusPending, models.TaskStatusInProgress, models.TaskStatusOnHold,
	} {
		t.Run(string(reopenAs), func(t *testing.T) {
			s := newEmptyService()
			past, future := time.Now().AddDate(-1, 0, 0), time.Now().AddDate(1, 0, 0)
			late, err := s.CreateTask(models.CreateTaskRequest{Title: "late", DueDate: &past})
			if err != nil {
				t.Fatalf("CreateTask: %v", err)
			}
			if _, err := s.CreateTask(models.CreateTaskRequest{Title: "upcoming", DueDate: &future}); err != nil {
				t.Fatalf("CreateTask: %v", err)
			}
			assertListed := func(step string, want ...string) {
				t.Helper()
				resp, err := s.ListOverdueTasks(models.ListTasksQuery{})
				if err != nil {
					t.Fatalf("%s: ListOverdueTasks: %v", step, err)
				}
				if got := taskIDs(resp.Tasks); !slices.Equal(got, want) {
					t.Errorf("%s: task IDs = %q, want %q", step, got, want)
				}
			}
			setStatus := func(status models.TaskStatus) {
				t.Helper()
				if _, err := s.UpdateTaskStatus(late.ID, status); err != nil {
					t.Fatalf("UpdateTaskStatus(%s): %v", status, err)
				}
			}

			assertListed("before completion", late.ID)
			setStatus(models.TaskStatusCompleted)
			assertListed("completed")
			setStatus(reopenAs)
			if late.CompletedAt == nil {
				t.Fatal("completed_at was not kept, so the reopened case is not exercised")
			}
			assertListed("reopened", late.ID)
		})
	}
}

func TestListOverdueDefaultOrderIsDueDateThenID(t *testing.T) {
	s := newEmptyService()
	zone := time.FixedZone("UTC+5", 5*60*60)
	// ID order disagrees with due date order. Each due date is shared by many
	// tasks, so map iteration order cannot produce the result by chance.
	groups := []struct {
		prefix string
		offset time.Duration
	}{
		{prefix: "c", offset: -72 * time.Hour},
		{prefix: "a", offset: -48 * time.Hour},
		{prefix: "b", offset: -24 * time.Hour},
	}
	var want []string
	for _, group := range groups {
		for i := 0; i < 10; i++ {
			id := fmt.Sprintf("%s-%02d", group.prefix, i)
			due := *dueIn(group.offset)
			if i%2 == 1 {
				due = due.In(zone) // the same instant, so still a tie
			}
			putTask(s, models.Task{ID: id, DueDate: &due})
			want = append(want, id)
		}
	}

	for i := 0; i < 20; i++ {
		resp := listOverdue(t, s, models.ListTasksQuery{PageSize: 100})
		assertIDs(t, resp.Tasks, want...)
		if t.Failed() {
			return
		}
	}
}

func TestListOverdueFilters(t *testing.T) {
	s := newEmptyService()
	alice, bob := "alice", "bob"
	put := func(id string, status models.TaskStatus, assignee *string, due *time.Time, tags ...string) {
		putTask(s, models.Task{ID: id, Status: status, AssignedTo: assignee, DueDate: due, Tags: tags})
	}
	put("a", models.TaskStatusPending, &alice, dueIn(-6*time.Hour), "red", "blue")
	put("b", models.TaskStatusInProgress, &alice, dueIn(-5*time.Hour), "red")
	put("c", models.TaskStatusOnHold, &bob, dueIn(-4*time.Hour), "red", "blue")
	put("d", models.TaskStatusPending, nil, dueIn(-3*time.Hour), "blue")
	// None of these is overdue, although they match the filters below.
	put("e", models.TaskStatusCompleted, &alice, dueIn(-2*time.Hour), "red", "blue")
	put("f", models.TaskStatusCancelled, &alice, dueIn(-2*time.Hour), "red", "blue")
	put("g", models.TaskStatusPending, &alice, dueIn(time.Hour), "red", "blue")
	put("h", models.TaskStatusPending, &alice, nil, "red", "blue")

	tests := []struct {
		name  string
		query models.ListTasksQuery
		want  []string
	}{
		{name: "no filter", want: []string{"a", "b", "c", "d"}},
		{name: "status pending", query: models.ListTasksQuery{Status: models.TaskStatusPending}, want: []string{"a", "d"}},
		{name: "status in_progress", query: models.ListTasksQuery{Status: models.TaskStatusInProgress}, want: []string{"b"}},
		{name: "status on_hold", query: models.ListTasksQuery{Status: models.TaskStatusOnHold}, want: []string{"c"}},
		{name: "status completed", query: models.ListTasksQuery{Status: models.TaskStatusCompleted}},
		{name: "status cancelled", query: models.ListTasksQuery{Status: models.TaskStatusCancelled}},
		{name: "assigned_to", query: models.ListTasksQuery{AssignedTo: "alice"}, want: []string{"a", "b"}},
		{name: "unknown assignee", query: models.ListTasksQuery{AssignedTo: "carol"}},
		{name: "one tag", query: models.ListTasksQuery{Tags: "red"}, want: []string{"a", "b", "c"}},
		{name: "all tags required", query: models.ListTasksQuery{Tags: "red,blue"}, want: []string{"a", "c"}},
		{name: "tags trimmed", query: models.ListTasksQuery{Tags: " red , blue "}, want: []string{"a", "c"}},
		{name: "assignee and tags", query: models.ListTasksQuery{AssignedTo: "bob", Tags: "red"}, want: []string{"c"}},
		{
			name:  "status, assignee and tags",
			query: models.ListTasksQuery{Status: models.TaskStatusPending, AssignedTo: "alice", Tags: "red,blue"},
			want:  []string{"a"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := listOverdue(t, s, tt.query)
			if len(tt.want) == 0 {
				assertEmptyPage(t, resp, 0)
				return
			}
			assertIDs(t, resp.Tasks, tt.want...)
			if resp.TotalCount != len(tt.want) || resp.NextPageToken != "" {
				t.Errorf("total=%d token=%q, want total=%d token=\"\"", resp.TotalCount, resp.NextPageToken, len(tt.want))
			}
		})
	}
}

// newTiedService holds 30 overdue tasks in which every sort key is shared by
// several tasks. There are more than 12, so sort.Slice is not stable over them.
func newTiedService() (s *TaskService, idsInOrder []string) {
	s = newEmptyService()
	priorities := []models.TaskPriority{
		models.TaskPriorityLow, models.TaskPriorityMedium,
		models.TaskPriorityHigh, models.TaskPriorityCritical,
	}
	for i := 0; i < 30; i++ {
		// 7 and 30 are coprime: each ID occurs once, unrelated to the sort keys.
		id := fmt.Sprintf("id-%02d", (i*7)%30)
		putTask(s, models.Task{
			ID:        id,
			Priority:  priorities[i%len(priorities)],
			CreatedAt: overdueNow.Add(time.Duration(i%5-100) * time.Hour),
			DueDate:   dueIn(-time.Duration(i%3+1) * time.Hour),
		})
		idsInOrder = append(idsInOrder, id)
	}
	slices.Sort(idsInOrder)
	return s, idsInOrder
}

func TestListOverdueExplicitSortOrderWithTies(t *testing.T) {
	// before reports whether a must come strictly ahead of b.
	tests := []struct {
		order  models.SortOrder
		before func(a, b models.Task) bool
	}{
		{order: models.SortOrderCreatedAtAsc, before: func(a, b models.Task) bool { return a.CreatedAt.Before(b.CreatedAt) }},
		{order: models.SortOrderCreatedAtDesc, before: func(a, b models.Task) bool { return a.CreatedAt.After(b.CreatedAt) }},
		{order: models.SortOrderDueDateAsc, before: func(a, b models.Task) bool { return a.DueDate.Before(*b.DueDate) }},
		{order: models.SortOrderDueDateDesc, before: func(a, b models.Task) bool { return a.DueDate.After(*b.DueDate) }},
		{order: models.SortOrderPriorityAsc, before: func(a, b models.Task) bool { return a.Priority.GetValue() < b.Priority.GetValue() }},
		{order: models.SortOrderPriorityDesc, before: func(a, b models.Task) bool { return a.Priority.GetValue() > b.Priority.GetValue() }},
	}
	for _, tt := range tests {
		t.Run(string(tt.order), func(t *testing.T) {
			s, allIDs := newTiedService()
			query := models.ListTasksQuery{PageSize: 100, SortOrder: tt.order}
			first := listOverdue(t, s, query).Tasks

			got := taskIDs(first)
			slices.Sort(got)
			if !slices.Equal(got, allIDs) {
				t.Fatalf("listed IDs = %q, want each of %q once", got, allIDs)
			}
			for i := 1; i < len(first); i++ {
				if tt.before(first[i], first[i-1]) {
					t.Errorf("%s at index %d should come before %s", first[i].ID, i, first[i-1].ID)
				}
			}
			// Ties must keep their places from one request to the next.
			for i := 0; i < 20; i++ {
				assertIDs(t, listOverdue(t, s, query).Tasks, taskIDs(first)...)
				if t.Failed() {
					return
				}
			}
		})
	}
}

func TestListOverdueUnrecognisedSortOrderGivesIDOrder(t *testing.T) {
	s, allIDs := newTiedService()

	for _, order := range []models.SortOrder{"bogus", "DUE_DATE_ASC"} {
		resp := listOverdue(t, s, models.ListTasksQuery{PageSize: 100, SortOrder: order})
		assertIDs(t, resp.Tasks, allIDs...)
	}
}

func TestListOverduePageTraversal(t *testing.T) {
	s, allIDs := newTiedService()

	for _, order := range allSortOrders {
		full := taskIDs(listOverdue(t, s, models.ListTasksQuery{PageSize: 100, SortOrder: order}).Tasks)
		for _, pageSize := range []int{1, 4, 10, 29} {
			t.Run(fmt.Sprintf("sort=%q/page_size=%d", order, pageSize), func(t *testing.T) {
				query := models.ListTasksQuery{PageSize: pageSize, SortOrder: order}
				var seen []string
				// Bounded, so that a token that never ends cannot hang the test.
				for page := 0; page <= len(allIDs); page++ {
					resp := listOverdue(t, s, query)
					seen = append(seen, taskIDs(resp.Tasks)...)
					if resp.TotalCount != len(allIDs) {
						t.Fatalf("page %d: total = %d, want %d", page, resp.TotalCount, len(allIDs))
					}
					if resp.NextPageToken == "" {
						break
					}
					if want := strconv.Itoa((page + 1) * pageSize); resp.NextPageToken != want || len(resp.Tasks) != pageSize {
						t.Fatalf("page %d: len=%d token=%q, want len=%d token=%q",
							page, len(resp.Tasks), resp.NextPageToken, pageSize, want)
					}
					query.PageToken = resp.NextPageToken
				}

				if !slices.Equal(seen, full) {
					t.Errorf("paged IDs = %q, want %q", seen, full)
				}
				unique := slices.Clone(seen)
				slices.Sort(unique)
				if !slices.Equal(unique, allIDs) {
					t.Errorf("paged IDs have duplicates or gaps: %q", unique)
				}
			})
		}
	}
}

// newFiveOverdueService holds overdue tasks a to e, in default order.
func newFiveOverdueService() *TaskService {
	s := newEmptyService()
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		putTask(s, models.Task{ID: id, DueDate: dueIn(time.Duration(i-10) * time.Hour)})
	}
	return s
}

func TestListOverdueInvalidPageTokenStartsAtFirstPage(t *testing.T) {
	s := newFiveOverdueService()
	tokens := []string{
		"", "-1", "-2", "-5", "-1000", strconv.Itoa(math.MinInt), "-99999999999999999999",
		"abc", "1.5", "2abc", " 2",
	}
	for _, token := range tokens {
		t.Run(strconv.Quote(token), func(t *testing.T) {
			resp := listOverdue(t, s, models.ListTasksQuery{PageSize: 2, PageToken: token})
			assertIDs(t, resp.Tasks, "a", "b")
			if resp.NextPageToken != "2" || resp.TotalCount != 5 {
				t.Errorf("token=%q total=%d, want token=\"2\" total=5", resp.NextPageToken, resp.TotalCount)
			}
		})
	}
}

func TestListOverduePageTokenPastEnd(t *testing.T) {
	s := newFiveOverdueService()

	for _, token := range []string{"5", "6", "1000000", strconv.Itoa(math.MaxInt - 1), strconv.Itoa(math.MaxInt)} {
		t.Run(token, func(t *testing.T) {
			assertEmptyPage(t, listOverdue(t, s, models.ListTasksQuery{PageSize: 2, PageToken: token}), 5)
			assertEmptyPage(t, listOverdue(t, newEmptyService(), models.ListTasksQuery{PageSize: 2, PageToken: token}), 0)
		})
	}
}

func TestListOverdueEmptyResultIsNotNil(t *testing.T) {
	t.Run("no tasks", func(t *testing.T) {
		assertEmptyPage(t, listOverdue(t, newEmptyService(), models.ListTasksQuery{}), 0)
	})
	t.Run("nothing overdue", func(t *testing.T) {
		s := newEmptyService()
		putTask(s, models.Task{ID: "undated"})
		putTask(s, models.Task{ID: "upcoming", DueDate: dueIn(time.Hour)})
		putTask(s, models.Task{ID: "done", Status: models.TaskStatusCompleted, DueDate: dueIn(-time.Hour)})
		assertEmptyPage(t, listOverdue(t, s, models.ListTasksQuery{}), 0)
	})
	t.Run("filtered out", func(t *testing.T) {
		assertEmptyPage(t, listOverdue(t, newFiveOverdueService(), models.ListTasksQuery{Tags: "no-such-tag"}), 0)
	})
}

func TestSeededServiceHasNothingOverdue(t *testing.T) {
	s := NewTaskService()
	if len(s.tasks) != 2 {
		t.Fatalf("seeded tasks = %d, want 2", len(s.tasks))
	}

	resp, err := s.ListOverdueTasks(models.ListTasksQuery{})
	if err != nil {
		t.Fatalf("ListOverdueTasks: %v", err)
	}
	assertEmptyPage(t, resp, 0)

	// The seeds have no due date, so they do not become overdue later either.
	later, err := s.listOverdueTasks(models.ListTasksQuery{}, time.Now().AddDate(100, 0, 0))
	if err != nil {
		t.Fatalf("listOverdueTasks: %v", err)
	}
	assertEmptyPage(t, later, 0)
}

// putFullTask stores a task with every field set, so that a change to any of
// them is detectable. All of its times are in the past.
func putFullTask(s *TaskService, id string, status models.TaskStatus) *models.Task {
	assignee := "original"
	created := time.Date(2001, time.February, 3, 4, 5, 6, 7, time.UTC)
	updated, due, completed := created.Add(time.Hour), created.Add(2*time.Hour), created.Add(3*time.Hour)
	return putTask(s, models.Task{
		ID:          id,
		Title:       "title",
		Description: "description",
		Status:      status,
		Priority:    models.TaskPriorityCritical,
		Tags:        []string{"one", "two"},
		CreatedBy:   "creator",
		AssignedTo:  &assignee,
		CreatedAt:   created,
		UpdatedAt:   updated,
		DueDate:     &due,
		CompletedAt: &completed,
	})
}

// snapshotTask copies a task, including what its slice and pointers refer to.
func snapshotTask(task *models.Task) models.Task {
	snapshot := *task
	snapshot.Tags = slices.Clone(task.Tags)
	if task.AssignedTo != nil {
		assignee := *task.AssignedTo
		snapshot.AssignedTo = &assignee
	}
	if task.DueDate != nil {
		due := *task.DueDate
		snapshot.DueDate = &due
	}
	if task.CompletedAt != nil {
		completed := *task.CompletedAt
		snapshot.CompletedAt = &completed
	}
	return snapshot
}

// assignAndCheck assigns the task, then requires the new assignee, a refreshed
// updated_at and no other change, in both the returned and the stored task.
func assignAndCheck(t *testing.T, s *TaskService, id, assignee string) {
	t.Helper()
	stored, err := s.GetTask(id)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	// Put updated_at in the past, so that a refresh shows on a coarse clock too.
	stored.UpdatedAt = time.Date(2002, time.January, 1, 0, 0, 0, 0, time.UTC)
	before := snapshotTask(stored)
	start := time.Now()

	returned, err := s.AssignTask(id, assignee)
	if err != nil {
		t.Fatalf("AssignTask(%q): %v", assignee, err)
	}
	stored, err = s.GetTask(id)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}

	for name, task := range map[string]*models.Task{"returned": returned, "stored": stored} {
		after := snapshotTask(task)
		if after.AssignedTo == nil || *after.AssignedTo != assignee {
			t.Errorf("%s assigned_to = %v, want %q", name, after.AssignedTo, assignee)
		}
		if after.UpdatedAt.Before(start) || after.UpdatedAt.After(time.Now()) {
			t.Errorf("%s updated_at = %v, want the time of the call (from %v)", name, after.UpdatedAt, start)
		}
		after.AssignedTo, after.UpdatedAt = before.AssignedTo, before.UpdatedAt
		if !reflect.DeepEqual(after, before) {
			t.Errorf("%s task has other changes: got %+v, want %+v", name, after, before)
		}
	}
}

func TestAssignTaskAssignsAnUnassignedTask(t *testing.T) {
	s := newEmptyService()
	putFullTask(s, "task", models.TaskStatusPending).AssignedTo = nil

	assignAndCheck(t, s, "task", "alice")
}

func TestAssignTaskReassigns(t *testing.T) {
	s := newEmptyService()
	putFullTask(s, "task", models.TaskStatusInProgress)

	assignAndCheck(t, s, "task", "alice")
	assignAndCheck(t, s, "task", "bob")
}

func TestAssignTaskInAnyStatus(t *testing.T) {
	for _, status := range allStatuses {
		t.Run(string(status), func(t *testing.T) {
			s := newEmptyService()
			putFullTask(s, "task", status)

			assignAndCheck(t, s, "task", "alice")
		})
	}
}

func TestAssignTaskUnknownID(t *testing.T) {
	s := newEmptyService()
	existing := putFullTask(s, "task", models.TaskStatusPending)
	before := snapshotTask(existing)

	task, err := s.AssignTask("missing", "alice")

	// The handler recognises this exact message as NOT_FOUND.
	if want := "task with ID missing not found"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
	if task != nil {
		t.Errorf("task = %+v, want nil", task)
	}
	if len(s.tasks) != 1 || !reflect.DeepEqual(snapshotTask(existing), before) {
		t.Errorf("stored tasks changed: count=%d task=%+v", len(s.tasks), existing)
	}
}
