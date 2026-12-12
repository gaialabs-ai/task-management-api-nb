package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin"
)

func doHeaders(r http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestAuditEndpointFlow(t *testing.T) {
	r := newTestRouter(t)
	w := doHeaders(r, http.MethodPost, "/api/v1/tasks", `{"title":"audited"}`, map[string]string{"X-Actor": "alice", "X-Request-ID": "rid-9"})
	expectStatus(t, w, http.StatusCreated)
	var task models.Task
	decode(t, w, &task)

	expectStatus(t, doHeaders(r, http.MethodPut, "/api/v1/tasks/"+task.ID, `{"title":"renamed"}`, nil), http.StatusOK)
	expectStatus(t, doHeaders(r, http.MethodPatch, "/api/v1/tasks/"+task.ID+"/status", `{"status":"completed"}`, map[string]string{"X-Actor": "bob"}), http.StatusOK)

	var resp models.ListAuditResponse
	w = do(t, r, http.MethodGet, "/api/v1/tasks/"+task.ID+"/audit", nil)
	expectStatus(t, w, http.StatusOK)
	decode(t, w, &resp)
	if resp.Total != 3 || len(resp.Entries) != 3 {
		t.Fatalf("resp = %+v", resp)
	}
	e := resp.Entries
	if e[0].Action != models.AuditActionCreated || e[0].Actor != "alice" || e[0].RequestID != "rid-9" {
		t.Errorf("created entry = %+v", e[0])
	}
	if e[1].Action != models.AuditActionUpdated || e[1].Actor != "system" {
		t.Errorf("updated entry = %+v", e[1])
	}
	if e[2].Action != models.AuditActionStatusChanged || e[2].Actor != "bob" {
		t.Errorf("status entry = %+v", e[2])
	}
	if len(e[1].Changes) != 1 || e[1].Changes[0].Field != "title" || e[1].Changes[0].OldValue != "audited" || e[1].Changes[0].NewValue != "renamed" {
		t.Errorf("update changes = %+v", e[1].Changes)
	}
}

func TestAuditEndpointPagination(t *testing.T) {
	r := newTestRouter(t)
	var task models.Task
	decode(t, do(t, r, http.MethodPost, "/api/v1/tasks", map[string]string{"title": "p"}), &task)
	for _, title := range []string{"a", "b", "c", "d"} {
		expectStatus(t, do(t, r, http.MethodPut, "/api/v1/tasks/"+task.ID, map[string]string{"title": title}), http.StatusOK)
	}
	var seen int
	token := ""
	for i := 0; i < 10; i++ {
		path := "/api/v1/tasks/" + task.ID + "/audit?page_size=2"
		if token != "" {
			path += "&page_token=" + token
		}
		w := do(t, r, http.MethodGet, path, nil)
		expectStatus(t, w, http.StatusOK)
		var resp models.ListAuditResponse
		decode(t, w, &resp)
		seen += len(resp.Entries)
		if resp.NextPageToken == "" {
			break
		}
		token = resp.NextPageToken
	}
	if seen != 5 {
		t.Errorf("seen = %d, want 5", seen)
	}
	expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/"+task.ID+"/audit?page_size=0", nil), http.StatusBadRequest, "VALIDATION_ERROR")
	expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/"+task.ID+"/audit?page_token=bad", nil), http.StatusBadRequest, "VALIDATION_ERROR")
}

func TestAuditEndpointSurvivesDeletionAndUnknownTask(t *testing.T) {
	r := newTestRouter(t)
	var task models.Task
	decode(t, do(t, r, http.MethodPost, "/api/v1/tasks", map[string]string{"title": "gone"}), &task)
	expectStatus(t, do(t, r, http.MethodDelete, "/api/v1/tasks/"+task.ID, nil), http.StatusNoContent)

	w := do(t, r, http.MethodGet, "/api/v1/tasks/"+task.ID+"/audit", nil)
	expectStatus(t, w, http.StatusOK)
	var resp models.ListAuditResponse
	decode(t, w, &resp)
	if resp.Total != 2 || resp.Entries[1].Action != models.AuditActionDeleted {
		t.Errorf("resp = %+v", resp)
	}

	expectError(t, do(t, r, http.MethodGet, "/api/v1/tasks/does-not-exist/audit", nil), http.StatusNotFound, "NOT_FOUND")
}

func TestAuditEntriesAreLogged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	r := newRouterWithAudit(logging.New("info", "json", &buf))
	expectStatus(t, doHeaders(r, http.MethodPost, "/api/v1/tasks", `{"title":"x"}`, map[string]string{"X-Actor": "dave", "X-Request-ID": "log-rid"}), http.StatusCreated)
	out := buf.String()
	for _, want := range []string{`"msg":"audit entry recorded"`, `"actor":"dave"`, `"request_id":"log-rid"`, `"action":"created"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in logs:\n%s", want, out)
		}
	}
}
