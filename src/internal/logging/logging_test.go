package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func parseLines(t *testing.T, buf *bytes.Buffer) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		m := map[string]interface{}{}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("invalid JSON log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func newTestRouter(logger *slog.Logger) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID(logger), RequestLogger(logger), Recovery(logger))
	r.GET("/ok", func(c *gin.Context) {
		FromContext(c.Request.Context()).Info("handler ran")
		c.JSON(http.StatusOK, gin.H{"request_id": RequestIDFromContext(c.Request.Context())})
	})
	r.GET("/panic", func(c *gin.Context) {
		panic("secret internal detail")
	})
	return r
}

func TestNewFormatsAndLevels(t *testing.T) {
	var buf bytes.Buffer
	l := New("warn", "json", &buf)
	l.Info("hidden")
	l.Warn("shown", "k", "v")
	lines := parseLines(t, &buf)
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d: %s", len(lines), buf.String())
	}
	if lines[0]["msg"] != "shown" || lines[0]["k"] != "v" || lines[0]["level"] != "WARN" {
		t.Errorf("unexpected line: %v", lines[0])
	}

	buf.Reset()
	l = New("debug", "text", &buf)
	l.Debug("hello", "a", 1)
	out := buf.String()
	if !strings.Contains(out, "level=DEBUG") || !strings.Contains(out, "msg=hello") || !strings.Contains(out, "a=1") {
		t.Errorf("unexpected text output: %q", out)
	}
}

func TestContextHelpers(t *testing.T) {
	ctx := context.Background()
	if got := FromContext(ctx); got != slog.Default() {
		t.Errorf("expected default logger fallback")
	}
	if got := RequestIDFromContext(ctx); got != "" {
		t.Errorf("expected empty request id, got %q", got)
	}

	var buf bytes.Buffer
	l := New("info", "json", &buf)
	ctx = WithLogger(ctx, l)
	ctx = WithRequestID(ctx, "abc")
	if FromContext(ctx) != l {
		t.Errorf("expected stored logger")
	}
	if RequestIDFromContext(ctx) != "abc" {
		t.Errorf("expected request id abc")
	}
}

func TestRequestIDGeneratedAndLogged(t *testing.T) {
	var buf bytes.Buffer
	r := newTestRouter(New("info", "json", &buf))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ok?secret=1", nil))

	id := w.Header().Get("X-Request-ID")
	if id == "" {
		t.Fatalf("expected generated X-Request-ID header")
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["request_id"] != id {
		t.Errorf("context request id %q != header %q", body["request_id"], id)
	}

	lines := parseLines(t, &buf)
	if len(lines) != 2 {
		t.Fatalf("expected 2 log lines, got %d: %s", len(lines), buf.String())
	}
	// Handler line uses context logger enriched with request_id.
	if lines[0]["msg"] != "handler ran" || lines[0]["request_id"] != id {
		t.Errorf("unexpected handler line: %v", lines[0])
	}
	req := lines[1]
	if req["msg"] != "request completed" || req["method"] != "GET" || req["path"] != "/ok" ||
		req["request_id"] != id || req["status"] != float64(200) {
		t.Errorf("unexpected request line: %v", req)
	}
	if _, ok := req["latency"]; !ok {
		t.Errorf("expected latency field: %v", req)
	}
	if strings.Contains(buf.String(), "secret=1") {
		t.Errorf("query string must not be logged")
	}
}

func TestRequestIDPropagated(t *testing.T) {
	var buf bytes.Buffer
	r := newTestRouter(New("info", "json", &buf))

	req := httptest.NewRequest(http.MethodGet, "/ok", nil)
	req.Header.Set("X-Request-ID", "client-id-123")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if got := w.Header().Get("X-Request-ID"); got != "client-id-123" {
		t.Errorf("expected echoed id, got %q", got)
	}
	for _, l := range parseLines(t, &buf) {
		if l["request_id"] != "client-id-123" {
			t.Errorf("log line missing propagated id: %v", l)
		}
	}
}

func TestRequestIDRejectsInvalidValues(t *testing.T) {
	var buf bytes.Buffer
	r := newTestRouter(New("info", "json", &buf))

	req := httptest.NewRequest(http.MethodGet, "/ok", nil)
	req.Header.Set("X-Request-ID", strings.Repeat("a", 200))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	got := w.Header().Get("X-Request-ID")
	if got == "" || len(got) > 128 || got == strings.Repeat("a", 200) {
		t.Errorf("expected replacement id, got %q", got)
	}
}

func TestRecoveryHandlesPanic(t *testing.T) {
	var buf bytes.Buffer
	r := newTestRouter(New("info", "json", &buf))

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req.Header.Set("X-Request-ID", "panic-id")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "secret internal detail") {
		t.Errorf("panic details leaked in response: %s", w.Body.String())
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "INTERNAL_ERROR" {
		t.Errorf("unexpected error body: %s", w.Body.String())
	}
	if w.Header().Get("X-Request-ID") != "panic-id" {
		t.Errorf("expected request id header on panic response")
	}

	var panicLine, reqLine map[string]interface{}
	for _, l := range parseLines(t, &buf) {
		switch l["msg"] {
		case "panic recovered":
			panicLine = l
		case "request completed":
			reqLine = l
		}
	}
	if panicLine == nil {
		t.Fatalf("expected panic log line: %s", buf.String())
	}
	if panicLine["request_id"] != "panic-id" || panicLine["level"] != "ERROR" {
		t.Errorf("unexpected panic line: %v", panicLine)
	}
	if s, _ := panicLine["stack"].(string); s == "" {
		t.Errorf("expected stack in panic log")
	}
	if reqLine == nil || reqLine["status"] != float64(500) {
		t.Errorf("expected request line with status 500, got %v", reqLine)
	}
}
