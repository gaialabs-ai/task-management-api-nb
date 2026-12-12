package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
)

func TestListTasksInvalidParams(t *testing.T) {
	r := newTestRouter(t)
	tests := []struct {
		name  string
		query string
	}{
		{"legacy integer token", "?page_token=2"},
		{"garbage token", "?page_token=%21%21%21"},
		{"valid base64 non-cursor", "?page_token=aGVsbG8"},
		{"unknown priority", "?priority=urgent"},
		{"bad created_after", "?created_after=yesterday"},
		{"bad updated_before", "?updated_before=2024-13-45"},
		{"inverted created range", "?created_after=2030-01-01T00:00:00Z&created_before=2020-01-01T00:00:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := do(t, r, http.MethodGet, "/api/v1/tasks"+tt.query, nil)
			expectStatus(t, w, http.StatusBadRequest)
			var e models.ErrorResponse
			decode(t, w, &e)
			if e.Error.Code != "VALIDATION_ERROR" {
				t.Errorf("code = %q", e.Error.Code)
			}
		})
	}
}

func TestListTasksNewFilters(t *testing.T) {
	r := newTestRouter(t)
	base := listTasks(t, r, "").TotalCount
	createTask(t, r, map[string]interface{}{"title": "nf-crit", "priority": "critical"})
	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"priority critical", "?priority=critical", 1},
		{"priority low", "?priority=low", 0},
		{"created_by system", "?created_by=system", base + 1},
		{"created_by other", "?created_by=nobody", 0},
		{"created_after past", "?created_after=2000-01-01T00:00:00Z", base + 1},
		{"created_after future", "?created_after=2999-01-01T00:00:00Z", 0},
		{"created_before past", "?created_before=2000-01-01T00:00:00Z", 0},
		{"updated range covers now", "?updated_after=2000-01-01T00:00:00Z&updated_before=2999-01-01T00:00:00Z", base + 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := listTasks(t, r, tt.query).TotalCount; got != tt.want {
				t.Errorf("total = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestListTasksTokenBoundToFilters(t *testing.T) {
	r := newTestRouter(t)
	resp := listTasks(t, r, "?page_size=1")
	if resp.NextPageToken == "" {
		t.Fatal("expected next token")
	}
	w := do(t, r, http.MethodGet, "/api/v1/tasks?page_size=1&priority=high&page_token="+resp.NextPageToken, nil)
	expectStatus(t, w, http.StatusBadRequest)
}

func TestSearchTasksPagination(t *testing.T) {
	r := newTestRouter(t)
	for i := 0; i < 5; i++ {
		createTask(t, r, map[string]interface{}{"title": fmt.Sprintf("needle %d", i)})
	}
	seen := map[string]bool{}
	token := ""
	for pages := 0; pages < 10; pages++ {
		path := "/api/v1/tasks/search?q=needle&page_size=2"
		if token != "" {
			path += "&page_token=" + token
		}
		w := do(t, r, http.MethodGet, path, nil)
		expectStatus(t, w, http.StatusOK)
		var resp models.SearchTasksResponse
		decode(t, w, &resp)
		if resp.TotalCount != 5 {
			t.Fatalf("total = %d", resp.TotalCount)
		}
		for _, task := range resp.Tasks {
			if seen[task.ID] {
				t.Fatalf("duplicate %s", task.ID)
			}
			seen[task.ID] = true
		}
		if resp.NextPageToken == "" {
			break
		}
		token = resp.NextPageToken
	}
	if len(seen) != 5 {
		t.Errorf("saw %d, want 5", len(seen))
	}
	expectStatus(t, do(t, r, http.MethodGet, "/api/v1/tasks/search?q=needle&page_token=bad!", nil), http.StatusBadRequest)
	w := do(t, r, http.MethodGet, "/api/v1/tasks/search?q=needle&page_size=2", nil)
	var first models.SearchTasksResponse
	decode(t, w, &first)
	expectStatus(t, do(t, r, http.MethodGet, "/api/v1/tasks/search?q=other&page_token="+first.NextPageToken, nil), http.StatusBadRequest)
}

func TestListCommentsPagination(t *testing.T) {
	r := newTestRouter(t)
	task := createTask(t, r, map[string]interface{}{"title": "commented"})
	base := "/api/v1/tasks/" + task.ID + "/comments"
	for i := 0; i < 5; i++ {
		expectStatus(t, do(t, r, http.MethodPost, base, map[string]string{"author": "a", "body": fmt.Sprintf("c%d", i)}), http.StatusCreated)
	}
	seen := map[string]bool{}
	token, lastToken := "", ""
	for pages := 0; pages < 10; pages++ {
		path := base + "?page_size=2"
		if token != "" {
			path += "&page_token=" + token
		}
		w := do(t, r, http.MethodGet, path, nil)
		expectStatus(t, w, http.StatusOK)
		var resp models.ListCommentsResponse
		decode(t, w, &resp)
		if resp.Total != 5 || len(resp.Comments) > 2 {
			t.Fatalf("total=%d len=%d", resp.Total, len(resp.Comments))
		}
		for _, c := range resp.Comments {
			seen[c.ID] = true
		}
		if resp.NextPageToken == "" {
			break
		}
		token = resp.NextPageToken
		lastToken = token
	}
	if len(seen) != 5 {
		t.Errorf("saw %d, want 5", len(seen))
	}
	for _, q := range []string{"?page_token=zzz", "?page_size=0", "?page_size=101"} {
		expectStatus(t, do(t, r, http.MethodGet, base+q, nil), http.StatusBadRequest)
	}
	// A token from one task's comments is not valid for another task.
	other := createTask(t, r, map[string]interface{}{"title": "other"})
	expectStatus(t, do(t, r, http.MethodGet, "/api/v1/tasks/"+other.ID+"/comments?page_token="+lastToken, nil), http.StatusBadRequest)
}
