package server_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func idsOf(tasks []models.Task) []string {
	out := make([]string, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, t.ID)
	}
	return out
}

func seedMany(t *testing.T, n int) (http.Handler, []models.Task) {
	t.Helper()
	r := newRouter()
	var created []models.Task
	prios := []string{"low", "medium", "high", "critical"}
	for i := 0; i < n; i++ {
		created = append(created, createTask(t, r,
			fmt.Sprintf(`{"title":"bulk %d","priority":%q,"tags":["bulk"]}`, i, prios[i%4])))
	}
	return r, created
}

func TestPagination_DefaultOrderIsCreatedAtAscending(t *testing.T) {
	r, created := seedMany(t, 5)
	resp := listTasks(t, r, "")
	require.Len(t, resp.Tasks, 7)
	assert.Equal(t, []string{seedTitle1, seedTitle2}, titles(resp.Tasks[:2]))
	assert.Equal(t, idsOf(created), idsOf(resp.Tasks[2:]))
}

func TestPagination_CreatedAtDesc(t *testing.T) {
	r, created := seedMany(t, 3)
	resp := listTasks(t, r, "sort_order=created_at_desc&page_size=3")
	assert.Equal(t, created[2].ID, resp.Tasks[0].ID)
}

func TestPagination_OrderStableAcrossRepeatedCalls(t *testing.T) {
	r, _ := seedMany(t, 12)
	for _, order := range []string{"", "priority_asc", "priority_desc", "due_date_asc", "due_date_desc", "created_at_desc"} {
		first := idsOf(listTasks(t, r, "page_size=100&sort_order="+order).Tasks)
		for i := 0; i < 5; i++ {
			assert.Equal(t, first, idsOf(listTasks(t, r, "page_size=100&sort_order="+order).Tasks), order)
		}
	}
}

func TestPagination_FullTraversalAllSortOrders(t *testing.T) {
	r, _ := seedMany(t, 23)
	for _, order := range []string{"", "created_at_desc", "priority_asc", "priority_desc", "due_date_asc", "due_date_desc"} {
		for _, size := range []int{1, 4, 10} {
			t.Run(fmt.Sprintf("%s/%d", order, size), func(t *testing.T) {
				all := idsOf(listTasks(t, r, "page_size=100&sort_order="+order).Tasks)
				var got []string
				token := ""
				for i := 0; i < 100; i++ {
					q := fmt.Sprintf("page_size=%d&sort_order=%s", size, order)
					if token != "" {
						q += "&page_token=" + url.QueryEscape(token)
					}
					p := listTasks(t, r, q)
					assert.Equal(t, 25, p.TotalCount)
					got = append(got, idsOf(p.Tasks)...)
					if token = p.NextPageToken; token == "" {
						break
					}
				}
				assert.Equal(t, all, got, "traversal equals single-page order, no dupes or gaps")
			})
		}
	}
}

func TestPagination_MutationBetweenPages(t *testing.T) {
	r, created := seedMany(t, 8)
	p1 := listTasks(t, r, "page_size=3")
	require.Len(t, p1.Tasks, 3)
	seen := map[string]bool{}
	for _, id := range idsOf(p1.Tasks) {
		seen[id] = true
	}

	// Delete a seen task, delete an unseen task, update one, and create one.
	require.Equal(t, http.StatusNoContent, do(r, http.MethodDelete, "/api/v1/tasks/"+p1.Tasks[0].ID, "").Code)
	deleted := created[6].ID
	require.Equal(t, http.StatusNoContent, do(r, http.MethodDelete, "/api/v1/tasks/"+deleted, "").Code)
	require.Equal(t, http.StatusOK, do(r, http.MethodPatch, "/api/v1/tasks/"+created[4].ID+"/status", `{"status":"on_hold"}`).Code)
	late := createTask(t, r, `{"title":"late arrival"}`)

	token := p1.NextPageToken
	for token != "" {
		p := listTasks(t, r, "page_size=3&page_token="+url.QueryEscape(token))
		for _, id := range idsOf(p.Tasks) {
			assert.False(t, seen[id], "duplicate %s", id)
			seen[id] = true
		}
		token = p.NextPageToken
	}
	assert.False(t, seen[deleted])
	assert.True(t, seen[late.ID])
	assert.True(t, seen[created[4].ID])
	assert.True(t, seen[created[7].ID])
}

func TestPagination_Search(t *testing.T) {
	r, _ := seedMany(t, 9)
	all := decodeBody[models.SearchTasksResponse](t, do(r, http.MethodGet, "/api/v1/tasks/search?q=bulk&page_size=100", ""))
	require.Len(t, all.Tasks, 9)
	assert.Empty(t, all.NextPageToken)

	var got []string
	token := ""
	for i := 0; i < 20; i++ {
		path := "/api/v1/tasks/search?q=bulk&page_size=2"
		if token != "" {
			path += "&page_token=" + url.QueryEscape(token)
		}
		w := do(r, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, w.Code)
		p := decodeBody[models.SearchTasksResponse](t, w)
		assert.Equal(t, 9, p.TotalCount)
		got = append(got, idsOf(p.Tasks)...)
		if token = p.NextPageToken; token == "" {
			break
		}
	}
	assert.Equal(t, idsOf(all.Tasks), got)

	for _, bad := range []string{"abc", "1", "e30"} {
		requireError(t, do(r, http.MethodGet, "/api/v1/tasks/search?q=bulk&page_token="+bad, ""), http.StatusBadRequest, "VALIDATION_ERROR")
	}
}

func TestFilters_Combinations(t *testing.T) {
	r := newRouter()
	due := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	a := createTask(t, r, fmt.Sprintf(`{"title":"A","priority":"high","assigned_to":"bob","due_date":%q,"tags":["x","y"]}`, due.Format(time.RFC3339)))
	b := createTask(t, r, `{"title":"B","priority":"low","tags":["x"]}`)
	require.Equal(t, http.StatusOK, do(r, http.MethodPatch, "/api/v1/tasks/"+b.ID+"/status", `{"status":"completed"}`).Code)

	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"multi-status", "status=pending,completed", 4},
		{"multi-status subset", "status=completed,on_hold", 1},
		{"priority single", "priority=high", 2},
		{"priority multi", "priority=high,low", 3},
		{"created_by", "created_by=system", 4},
		{"created_by none", "created_by=nobody", 0},
		{"status and priority", "status=pending&priority=high", 2},
		{"status priority tag assignee", "status=pending&priority=high&tags=x,y&assigned_to=bob", 1},
		{"due_after date", "due_after=" + time.Now().Format("2006-01-02"), 1},
		{"due_before before due", "due_before=" + time.Now().Format("2006-01-02"), 0},
		{"due range rfc3339", "due_after=" + url.QueryEscape(due.Add(-time.Hour).Format(time.RFC3339)) + "&due_before=" + url.QueryEscape(due.Add(time.Hour).Format(time.RFC3339)), 1},
		{"created_after future", "created_after=" + url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339)), 0},
		{"created_before future", "created_before=" + url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339)), 4},
		{"created range", "created_after=2000-01-01&created_before=2100-01-01", 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := listTasks(t, r, tt.query)
			assert.Equal(t, tt.want, resp.TotalCount)
		})
	}
	assert.Equal(t, a.ID, listTasks(t, r, "assigned_to=bob").Tasks[0].ID)

	t.Run("filters combine with pagination", func(t *testing.T) {
		p1 := listTasks(t, r, "priority=high,medium,low&page_size=1")
		assert.Equal(t, 4, p1.TotalCount)
		require.NotEmpty(t, p1.NextPageToken)
		p2 := listTasks(t, r, "priority=high,medium,low&page_size=1&page_token="+url.QueryEscape(p1.NextPageToken))
		assert.Equal(t, 4, p2.TotalCount)
		assert.NotEqual(t, p1.Tasks[0].ID, p2.Tasks[0].ID)
	})
}

func TestFilters_InvalidValuesReturn400(t *testing.T) {
	r := newRouter()
	for _, q := range []string{
		"status=bogus",
		"status=pending,bogus",
		"priority=urgent",
		"due_after=yesterday",
		"created_before=2024-13-45",
		"due_after=2030-01-02&due_before=2030-01-01",
		"created_after=2030-01-02&created_before=2030-01-01",
	} {
		t.Run(q, func(t *testing.T) {
			requireError(t, do(r, http.MethodGet, "/api/v1/tasks?"+q, ""), http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
}
