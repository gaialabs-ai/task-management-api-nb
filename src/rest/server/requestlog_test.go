package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
)

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func requestWithID(r http.Handler, path, id string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if id != "" {
		req.Header.Set("X-Request-ID", id)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRouterRequestIDBehaviour(t *testing.T) {
	var buf bytes.Buffer
	r := newRouterWithAudit(logging.New("info", "json", &buf))

	if requestWithID(r, "/api/v1/tasks/stats", "").Header().Get("X-Request-ID") == "" {
		t.Error("request id not generated")
	}
	if got := requestWithID(r, "/api/v1/tasks/stats", "client-id-1").Header().Get("X-Request-ID"); got != "client-id-1" {
		t.Errorf("incoming id not preserved: %q", got)
	}
	long := strings.Repeat("a", 200)
	if got := requestWithID(r, "/api/v1/tasks/stats", long).Header().Get("X-Request-ID"); got == long || got == "" {
		t.Errorf("over-long id not replaced: %q", got)
	}
}

func TestStatsAndExportLogsCarryRequestIDWithoutBodies(t *testing.T) {
	var buf bytes.Buffer
	r := newRouterWithAudit(logging.New("info", "json", &buf))
	createTask(t, r, map[string]interface{}{"title": "SECRET-TITLE-XYZ", "description": "SECRET-DESC"})
	buf.Reset()

	requestWithID(r, "/api/v1/tasks/stats", "req-stats")
	requestWithID(r, "/api/v1/tasks/export", "req-export")

	found := map[string]bool{}
	for _, m := range logLines(t, &buf) {
		if m["msg"] != "request completed" {
			continue
		}
		path, _ := m["path"].(string)
		id, _ := m["request_id"].(string)
		if id == "" || m["method"] != "GET" || m["status"] != float64(200) || m["latency"] == nil {
			t.Errorf("incomplete log line: %v", m)
		}
		found[path+"|"+id] = true
	}
	if !found["/api/v1/tasks/stats|req-stats"] || !found["/api/v1/tasks/export|req-export"] {
		t.Errorf("missing request log lines: %v", found)
	}
	if strings.Contains(buf.String(), "SECRET-") {
		t.Error("logs must not contain response bodies")
	}
}
