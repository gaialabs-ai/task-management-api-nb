package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newTestRouter(buf *bytes.Buffer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewJSONHandler(buf, nil))
	r := gin.New()
	r.Use(RequestLogger(logger), Recovery(logger))
	r.GET("/ok", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/boom", func(c *gin.Context) {
		_ = c.Error(errors.New("db exploded"))
		c.String(http.StatusInternalServerError, "fail")
	})
	r.GET("/panic", func(c *gin.Context) { panic("kaboom") })
	return r
}

func records(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("invalid log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func TestRequestLogger500LogsError(t *testing.T) {
	var buf bytes.Buffer
	r := newTestRouter(&buf)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/boom?secret=1", nil))

	recs := records(t, &buf)
	if len(recs) != 1 {
		t.Fatalf("got %d records, want 1", len(recs))
	}
	rec := recs[0]
	if rec["level"] != "ERROR" || rec["path"] != "/boom" || rec["method"] != "GET" || rec["status"] != float64(500) {
		t.Errorf("unexpected record: %v", rec)
	}
	if !strings.Contains(rec["error"].(string), "db exploded") {
		t.Errorf("error text missing: %v", rec)
	}
	if _, ok := rec["latency"]; !ok {
		t.Errorf("latency missing")
	}
	if strings.Contains(buf.String(), "secret") {
		t.Errorf("query string leaked into logs")
	}
}

func TestRequestLogger200NoError(t *testing.T) {
	var buf bytes.Buffer
	r := newTestRouter(&buf)
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ok", nil))

	for _, rec := range records(t, &buf) {
		if rec["level"] == "ERROR" {
			t.Errorf("unexpected error record: %v", rec)
		}
	}
	if len(records(t, &buf)) != 1 {
		t.Errorf("expected one record")
	}
}

func TestRecoveryLogsPanicThroughSlog(t *testing.T) {
	var buf bytes.Buffer
	r := newTestRouter(&buf)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	found := false
	for _, rec := range records(t, &buf) {
		if rec["msg"] == "panic recovered" && rec["level"] == "ERROR" && rec["path"] == "/panic" {
			found = true
		}
	}
	if !found {
		t.Errorf("panic record not found: %s", buf.String())
	}
}
