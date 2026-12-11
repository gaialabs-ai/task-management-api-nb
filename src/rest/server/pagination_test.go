package server_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedTasks creates n tasks titled "pg-NN" (priority alternates low/high).
func seedTasks(t *testing.T, n int) *routerT {
	t.Helper()
	router, svc := testutil.NewRouter(t)
	for i := 0; i < n; i++ {
		p := models.TaskPriorityLow
		if i%2 == 1 {
			p = models.TaskPriorityHigh
		}
		_, err := svc.CreateTask(models.CreateTaskRequest{Title: fmt.Sprintf("pg-%02d", i), Priority: p, Tags: []string{"pg"}})
		require.NoError(t, err)
	}
	return &routerT{do: func(path string) resp { return do(router, http.MethodGet, path, nil) }, router: router}
}

type routerT struct {
	do     func(string) resp
	router *gin.Engine
}

func TestListTasksPaginationAndFilters(t *testing.T) {
	r := seedTasks(t, 7) // plus 2 seed tasks = 9 total
	tests := []struct {
		name      string
		query     string
		wantCode  int
		wantTotal int
		wantLen   int
		wantNext  string
	}{
		{"default page", "", 200, 9, 9, ""},
		{"first page", "?page_size=4", 200, 9, 4, "4"},
		{"second page", "?page_size=4&page_token=4", 200, 9, 4, "8"},
		{"last page", "?page_size=4&page_token=8", 200, 9, 1, ""},
		{"empty page past end", "?page_size=4&page_token=50", 200, 9, 0, ""},
		{"page_size min boundary", "?page_size=1", 200, 9, 1, "1"},
		{"page_size max boundary", "?page_size=100", 200, 9, 9, ""},
		{"page_size too small", "?page_size=0", 400, 0, 0, ""},
		{"page_size too large", "?page_size=101", 400, 0, 0, ""},
		{"token non-numeric", "?page_token=abc", 400, 0, 0, ""},
		{"token negative", "?page_token=-1", 400, 0, 0, ""},
		{"token float", "?page_token=1.5", 400, 0, 0, ""},
		{"filter priority", "?priority=high", 200, 4, 4, ""},
		{"filter priority paged", "?priority=low&tags=pg&page_size=2", 200, 4, 2, "2"},
		{"filter priority invalid", "?priority=urgent", 400, 0, 0, ""},
		{"filter created_by", "?created_by=system", 200, 9, 9, ""},
		{"filter created_by none", "?created_by=nobody", 200, 0, 0, ""},
		{"created_after future", "?created_after=2999-01-01", 200, 0, 0, ""},
		{"created_after past", "?created_after=2000-01-01T00:00:00Z", 200, 9, 9, ""},
		{"created_before past", "?created_before=2000-01-01", 200, 0, 0, ""},
		{"updated_after past", "?updated_after=2000-01-01", 200, 9, 9, ""},
		{"updated_before future", "?updated_before=2999-01-01", 200, 9, 9, ""},
		{"date range inverted", "?created_after=2999-01-01&created_before=2000-01-01", 400, 0, 0, ""},
		{"date malformed", "?created_after=yesterday", 400, 0, 0, ""},
		{"updated malformed", "?updated_before=12/31/2020", 400, 0, 0, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := r.do("/api/v1/tasks" + tc.query)
			require.Equal(t, tc.wantCode, w.Code, w.Body.String())
			if tc.wantCode != 200 {
				assertError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
				return
			}
			b := w.json(t)
			assert.EqualValues(t, tc.wantTotal, b["total_count"])
			tasks, _ := b["tasks"].([]any)
			assert.Len(t, tasks, tc.wantLen)
			if tc.wantNext == "" {
				assert.NotContains(t, b, "next_page_token")
			} else {
				assert.Equal(t, tc.wantNext, b["next_page_token"])
			}
		})
	}

	t.Run("pages are disjoint and complete", func(t *testing.T) {
		seen := map[string]bool{}
		token := ""
		for i := 0; i < 20; i++ {
			q := "?page_size=2"
			if token != "" {
				q += "&page_token=" + token
			}
			b := r.do("/api/v1/tasks" + q).json(t)
			for _, x := range b["tasks"].([]any) {
				id := x.(map[string]any)["id"].(string)
				assert.False(t, seen[id], "duplicate %s", id)
				seen[id] = true
			}
			token, _ = b["next_page_token"].(string)
			if token == "" {
				break
			}
		}
		assert.Len(t, seen, 9)
	})
}

func TestSearchTasksPaginationAndFilters(t *testing.T) {
	r := seedTasks(t, 5) // 5 tasks with title pg-NN and tag pg
	tests := []struct {
		name      string
		query     string
		wantCode  int
		wantTotal int
		wantLen   int
		wantNext  string
	}{
		{"all matches", "?q=pg", 200, 5, 5, ""},
		{"first page", "?q=pg&page_size=2", 200, 5, 2, "2"},
		{"middle page", "?q=pg&page_size=2&page_token=2", 200, 5, 2, "4"},
		{"last page", "?q=pg&page_size=2&page_token=4", 200, 5, 1, ""},
		{"past end", "?q=pg&page_size=2&page_token=10", 200, 5, 0, ""},
		{"no matches", "?q=zzz", 200, 0, 0, ""},
		{"invalid token", "?q=pg&page_token=bad", 400, 0, 0, ""},
		{"negative token", "?q=pg&page_token=-2", 400, 0, 0, ""},
		{"priority filter", "?q=pg&priority=high", 200, 2, 2, ""},
		{"priority invalid", "?q=pg&priority=nope", 400, 0, 0, ""},
		{"created_by filter", "?q=pg&created_by=other", 200, 0, 0, ""},
		{"created_after future", "?q=pg&created_after=2999-01-01", 200, 0, 0, ""},
		{"updated_before past", "?q=pg&updated_before=2000-01-01", 200, 0, 0, ""},
		{"bad date", "?q=pg&created_before=xx", 400, 0, 0, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := r.do("/api/v1/tasks/search" + tc.query)
			require.Equal(t, tc.wantCode, w.Code, w.Body.String())
			if tc.wantCode != 200 {
				assertError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
				return
			}
			b := w.json(t)
			assert.EqualValues(t, tc.wantTotal, b["total_count"])
			assert.Len(t, b["tasks"], tc.wantLen)
			if tc.wantNext == "" {
				assert.NotContains(t, b, "next_page_token")
			} else {
				assert.Equal(t, tc.wantNext, b["next_page_token"])
			}
		})
	}
}

func TestListCommentsPaginationAndFilters(t *testing.T) {
	router, svc := testutil.NewRouter(t)
	task, err := svc.CreateTask(models.CreateTaskRequest{Title: "with comments"})
	require.NoError(t, err)
	base := "/api/v1/tasks/" + task.ID + "/comments"
	for i := 0; i < 5; i++ {
		author := "alice"
		if i%2 == 1 {
			author = "bob"
		}
		w := do(router, http.MethodPost, base, map[string]any{"author": author, "body": fmt.Sprintf("c%d", i)})
		require.Equal(t, http.StatusCreated, w.Code)
		time.Sleep(2 * time.Millisecond)
	}
	get := func(q string) resp { return do(router, http.MethodGet, base+q, nil) }

	tests := []struct {
		name      string
		query     string
		wantCode  int
		wantTotal int
		wantLen   int
		wantNext  string
	}{
		{"all", "", 200, 5, 5, ""},
		{"first page", "?page_size=2", 200, 5, 2, "2"},
		{"second page", "?page_size=2&page_token=2", 200, 5, 2, "4"},
		{"last page", "?page_size=2&page_token=4", 200, 5, 1, ""},
		{"past end", "?page_size=2&page_token=9", 200, 5, 0, ""},
		{"page_size 0", "?page_size=0", 400, 0, 0, ""},
		{"page_size 101", "?page_size=101", 400, 0, 0, ""},
		{"page_size abc", "?page_size=abc", 400, 0, 0, ""},
		{"bad token", "?page_token=%21", 400, 0, 0, ""},
		{"author filter", "?author=alice", 200, 3, 3, ""},
		{"author filter paged", "?author=alice&page_size=2", 200, 3, 2, "2"},
		{"author none", "?author=carol", 200, 0, 0, ""},
		{"created_after future", "?created_after=2999-01-01", 200, 0, 0, ""},
		{"created_before past", "?created_before=2000-01-01", 200, 0, 0, ""},
		{"created_after past", "?created_after=2000-01-01", 200, 5, 5, ""},
		{"inverted range", "?created_after=2999-01-01&created_before=2000-01-01", 400, 0, 0, ""},
		{"bad date", "?created_after=soon", 400, 0, 0, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := get(tc.query)
			require.Equal(t, tc.wantCode, w.Code, w.Body.String())
			if tc.wantCode != 200 {
				assertError(t, w, http.StatusBadRequest, "VALIDATION_ERROR")
				return
			}
			b := w.json(t)
			assert.EqualValues(t, tc.wantTotal, b["total"])
			assert.Len(t, b["comments"], tc.wantLen)
			if tc.wantNext == "" {
				assert.NotContains(t, b, "next_page_token")
			} else {
				assert.Equal(t, tc.wantNext, b["next_page_token"])
			}
		})
	}

	t.Run("pages keep creation order", func(t *testing.T) {
		var bodies []string
		token := ""
		for {
			q := "?page_size=2"
			if token != "" {
				q += "&page_token=" + token
			}
			b := get(q).json(t)
			for _, c := range b["comments"].([]any) {
				bodies = append(bodies, c.(map[string]any)["body"].(string))
			}
			token, _ = b["next_page_token"].(string)
			if token == "" {
				break
			}
		}
		assert.Equal(t, []string{"c0", "c1", "c2", "c3", "c4"}, bodies)
	})

	t.Run("unknown task is 404", func(t *testing.T) {
		assertError(t, do(router, http.MethodGet, "/api/v1/tasks/"+missingID+"/comments?page_size=2", nil), http.StatusNotFound, "NOT_FOUND")
	})
}
