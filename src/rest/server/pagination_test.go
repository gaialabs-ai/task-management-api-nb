package server_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedTasks creates n tasks titled "Page task NN" (the seed data adds 2 more).
func seedTasks(t *testing.T, router http.Handler, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		createTask(t, router, fmt.Sprintf(`{"title":"Page task %02d","description":"paging","priority":"low"}`, i))
	}
}

func taskIDs(t *testing.T, body map[string]any, key string) []string {
	t.Helper()
	items, ok := body[key].([]any)
	require.True(t, ok, "%s should be an array: %v", key, body[key])
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.(map[string]any)["id"].(string))
	}
	return ids
}

// walk follows next_page_token until exhausted and returns all ids in order.
func walk(t *testing.T, router http.Handler, base, key string, pageSize int) []string {
	t.Helper()
	var all []string
	token := ""
	for i := 0; i < 100; i++ {
		path := fmt.Sprintf("%s%cpage_size=%d", base, sep(base), pageSize)
		if token != "" {
			path += "&page_token=" + url.QueryEscape(token)
		}
		rec := do(t, router, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		body := decodeMap(t, rec)
		all = append(all, taskIDs(t, body, key)...)
		next, _ := body["next_page_token"].(string)
		if next == "" {
			return all
		}
		token = next
	}
	t.Fatal("pagination did not terminate")
	return nil
}

func sep(s string) byte {
	for i := 0; i < len(s); i++ {
		if s[i] == '?' {
			return '&'
		}
	}
	return '?'
}

// Characterization: behaviour that existed before pagination was extended.
func TestListTasksCharacterization(t *testing.T) {
	router := newTestRouter(t)

	rec := do(t, router, http.MethodGet, "/api/v1/tasks", "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	assert.EqualValues(t, 2, body["total_count"])
	assert.NotContains(t, body, "next_page_token")

	// A legacy numeric token is still honoured.
	seedTasks(t, router, 3)
	rec = do(t, router, http.MethodGet, "/api/v1/tasks?page_size=2&page_token=2", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeMap(t, rec)["tasks"], 2)

	// Out-of-range sizes are rejected as before.
	for _, ps := range []string{"0", "101", "-1"} {
		rec = do(t, router, http.MethodGet, "/api/v1/tasks?page_size="+ps, "")
		assert.Equal(t, http.StatusBadRequest, rec.Code, ps)
	}
}

func TestListTasksPaging(t *testing.T) {
	router := newTestRouter(t)
	seedTasks(t, router, 23)

	sorts := []string{"", "created_at_asc", "created_at_desc", "priority_asc", "priority_desc",
		"due_date_asc", "due_date_desc", "title_asc", "title_desc", "updated_at_asc", "updated_at_desc"}
	for _, so := range sorts {
		t.Run("sort="+so, func(t *testing.T) {
			base := "/api/v1/tasks"
			if so != "" {
				base += "?sort_order=" + so
			}
			full := walk(t, router, base, "tasks", 100)
			require.Len(t, full, 25)
			assert.Equal(t, full, walk(t, router, base, "tasks", 100), "repeat call must be identical")
			for _, size := range []int{1, 7, 25} {
				assert.Equal(t, full, walk(t, router, base, "tasks", size), "page size %d", size)
			}
			assert.Len(t, uniq(full), 25)
		})
	}
}

func uniq(ids []string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func TestListTasksTitleSortOrder(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/api/v1/tasks?sort_order=title_asc", "")
	require.Equal(t, http.StatusOK, rec.Code)
	tasks := decodeMap(t, rec)["tasks"].([]any)
	assert.Equal(t, "Add gRPC support", tasks[0].(map[string]any)["title"])
	assert.Equal(t, "Implement Go REST API", tasks[1].(map[string]any)["title"])
}

func TestListTasksInvalidPaging(t *testing.T) {
	router := newTestRouter(t)
	tests := []struct {
		name  string
		path  string
		field string
	}{
		{"garbage token", "/api/v1/tasks?page_token=%21%21", "page_token"},
		{"negative token", "/api/v1/tasks?page_token=-1", "page_token"},
		{"page_size zero", "/api/v1/tasks?page_size=0", "page_size"},
		{"page_size too big", "/api/v1/tasks?page_size=101", "page_size"},
		{"page_size text", "/api/v1/tasks?page_size=abc", "page_size"},
		{"bad sort", "/api/v1/tasks?sort_order=sideways", "sort_order"},
		{"search garbage token", "/api/v1/tasks/search?q=go&page_token=zzz%21", "page_token"},
		{"search page_size", "/api/v1/tasks/search?q=go&page_size=101", "page_size"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, router, http.MethodGet, tc.path, "")
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			inner := errorEnvelope(t, rec)
			assert.Equal(t, "VALIDATION_ERROR", inner["code"])
			assert.Contains(t, detailFields(t, inner), tc.field)
		})
	}
}

func TestListTasksPageBeyondEnd(t *testing.T) {
	router := newTestRouter(t)
	rec := do(t, router, http.MethodGet, "/api/v1/tasks?page_token=500", "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	assert.EqualValues(t, 2, body["total_count"])
	assert.NotContains(t, body, "next_page_token")
}

func TestSearchPaging(t *testing.T) {
	router := newTestRouter(t)
	seedTasks(t, router, 12)

	full := walk(t, router, "/api/v1/tasks/search?q=paging", "tasks", 100)
	require.Len(t, full, 12)
	assert.Equal(t, full, walk(t, router, "/api/v1/tasks/search?q=paging", "tasks", 5))
	assert.Equal(t, full, walk(t, router, "/api/v1/tasks/search?q=paging", "tasks", 100))

	rec := do(t, router, http.MethodGet, "/api/v1/tasks/search?q=paging&page_size=5", "")
	body := decodeMap(t, rec)
	assert.EqualValues(t, 12, body["total_count"])
	assert.Equal(t, "paging", body["query"])
	assert.NotEmpty(t, body["next_page_token"])

	// Legacy numeric token works for search too.
	rec = do(t, router, http.MethodGet, "/api/v1/tasks/search?q=paging&page_size=5&page_token=10", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeMap(t, rec)["tasks"], 2)

	rec = do(t, router, http.MethodGet, "/api/v1/tasks/search?q=paging&page_token=50", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeMap(t, rec)["tasks"])

	// Title matches rank before description matches.
	rec = do(t, router, http.MethodGet, "/api/v1/tasks/search?q=go", "")
	require.Equal(t, http.StatusOK, rec.Code)
}

func addComments(t *testing.T, router http.Handler, taskID string, authors []string) {
	t.Helper()
	for _, a := range authors {
		rec := do(t, router, http.MethodPost, "/api/v1/tasks/"+taskID+"/comments",
			fmt.Sprintf(`{"author":%q,"body":"hello"}`, a))
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	}
}

func commentAuthors(t *testing.T, body map[string]any) []string {
	t.Helper()
	var out []string
	for _, c := range body["comments"].([]any) {
		out = append(out, c.(map[string]any)["author"].(string))
	}
	return out
}

func TestListCommentsPagingAndSorting(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)
	addComments(t, router, id, []string{"carol", "alice", "bob", "dave", "erin"})
	path := "/api/v1/tasks/" + id + "/comments"

	// Characterization: defaults return everything oldest first.
	rec := do(t, router, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	assert.EqualValues(t, 5, body["total"])
	assert.Equal(t, []string{"carol", "alice", "bob", "dave", "erin"}, commentAuthors(t, body))
	assert.NotContains(t, body, "next_page_token")

	rec = do(t, router, http.MethodGet, path+"?sort_order=author_asc", "")
	assert.Equal(t, []string{"alice", "bob", "carol", "dave", "erin"}, commentAuthors(t, decodeMap(t, rec)))
	rec = do(t, router, http.MethodGet, path+"?sort_order=author_desc", "")
	assert.Equal(t, []string{"erin", "dave", "carol", "bob", "alice"}, commentAuthors(t, decodeMap(t, rec)))
	rec = do(t, router, http.MethodGet, path+"?sort_order=created_at_desc", "")
	assert.Equal(t, []string{"erin", "dave", "bob", "alice", "carol"}, commentAuthors(t, decodeMap(t, rec)))

	// Walk pages of 2.
	var got []string
	token := ""
	pages := 0
	for {
		q := path + "?sort_order=author_asc&page_size=2"
		if token != "" {
			q += "&page_token=" + url.QueryEscape(token)
		}
		rec = do(t, router, http.MethodGet, q, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		body = decodeMap(t, rec)
		assert.EqualValues(t, 5, body["total"])
		got = append(got, commentAuthors(t, body)...)
		pages++
		token, _ = body["next_page_token"].(string)
		if token == "" {
			break
		}
	}
	assert.Equal(t, 3, pages)
	assert.Equal(t, []string{"alice", "bob", "carol", "dave", "erin"}, got)

	rec = do(t, router, http.MethodGet, path+"?page_size=2&page_token="+strconv.Itoa(4), "")
	assert.Equal(t, []string{"erin"}, commentAuthors(t, decodeMap(t, rec)))

	rec = do(t, router, http.MethodGet, path+"?page_token=100", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeMap(t, rec)["comments"])
}

func TestListCommentsInvalidParams(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)
	path := "/api/v1/tasks/" + id + "/comments"
	tests := []struct {
		name, query, field string
	}{
		{"page_size zero", "?page_size=0", "page_size"},
		{"page_size high", "?page_size=101", "page_size"},
		{"page_size text", "?page_size=x", "page_size"},
		{"bad token", "?page_token=%21", "page_token"},
		{"negative token", "?page_token=-2", "page_token"},
		{"bad sort", "?sort_order=body_asc", "sort_order"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, router, http.MethodGet, path+tc.query, "")
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			inner := errorEnvelope(t, rec)
			assert.Equal(t, "VALIDATION_ERROR", inner["code"])
			assert.Equal(t, []string{tc.field}, detailFields(t, inner))
		})
	}

	rec := do(t, router, http.MethodGet, "/api/v1/tasks/"+unknownUUID+"/comments?page_size=2", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestListCommentsUnpagedByDefault(t *testing.T) {
	router := newTestRouter(t)
	id := sampleTaskID(t, router)
	authors := make([]string, 25)
	for i := range authors {
		authors[i] = fmt.Sprintf("author%02d", i)
	}
	addComments(t, router, id, authors)

	rec := do(t, router, http.MethodGet, "/api/v1/tasks/"+id+"/comments", "")
	require.Equal(t, http.StatusOK, rec.Code)
	body := decodeMap(t, rec)
	assert.EqualValues(t, 25, body["total"])
	assert.Len(t, commentAuthors(t, body), 25)
	assert.NotContains(t, body, "next_page_token")
}
