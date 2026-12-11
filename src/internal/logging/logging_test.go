package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		m := map[string]any{}
		require.NoError(t, json.Unmarshal([]byte(line), &m), line)
		out = append(out, m)
	}
	return out
}

func newEngine(logger *slog.Logger) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestIDMiddleware(), AccessLogMiddleware(logger), RecoveryMiddleware(logger))
	r.GET("/ok", func(c *gin.Context) { c.String(200, "ok") })
	r.POST("/items/:id", func(c *gin.Context) { c.Status(http.StatusCreated) })
	r.GET("/boom", func(c *gin.Context) { panic("kaboom") })
	r.GET("/pipe", func(c *gin.Context) {
		panic(&net.OpError{Op: "write", Err: &os.SyscallError{Syscall: "write", Err: syscall.EPIPE}})
	})
	r.GET("/abort", func(c *gin.Context) { panic(http.ErrAbortHandler) })
	r.GET("/partial", func(c *gin.Context) {
		c.String(200, "partial")
		c.Writer.Flush()
		panic("late")
	})
	r.GET("/ctx", func(c *gin.Context) {
		c.String(200, RequestID(c.Request.Context())+"|"+c.GetString(GinRequestIDKey))
	})
	return r
}

func TestNew_FormatAndLevel(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, "info", "json")
	l.Debug("hidden")
	l.Info("shown", "k", "v")
	lines := parseLines(t, &buf)
	require.Len(t, lines, 1)
	assert.Equal(t, "shown", lines[0]["msg"])
	assert.Equal(t, "INFO", lines[0]["level"])
	assert.Equal(t, "v", lines[0]["k"])

	buf.Reset()
	l = New(&buf, "debug", "")
	l.Debug("dbg")
	assert.Len(t, parseLines(t, &buf), 1, "empty format defaults to JSON")

	buf.Reset()
	l = New(&buf, "warn", "text")
	l.Info("no")
	l.Warn("yes")
	out := buf.String()
	assert.Contains(t, out, "level=WARN")
	assert.NotContains(t, out, "no")
	assert.False(t, strings.HasPrefix(out, "{"))
}

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"debug": slog.LevelDebug, "DEBUG": slog.LevelDebug, "info": slog.LevelInfo,
		"warn": slog.LevelWarn, "warning": slog.LevelWarn, "error": slog.LevelError,
		"": slog.LevelInfo, "bogus": slog.LevelInfo,
	}
	for in, want := range cases {
		assert.Equal(t, want, ParseLevel(in), in)
	}
}

func TestRequestID_GeneratedAndPropagated(t *testing.T) {
	var buf bytes.Buffer
	r := newEngine(New(&buf, "info", "json"))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/ctx", nil))
	id := w.Header().Get(RequestIDHeader)
	_, err := uuid.Parse(id)
	require.NoError(t, err)
	assert.Equal(t, id+"|"+id, w.Body.String(), "ID in both context.Context and gin context")

	req := httptest.NewRequest("GET", "/ok", nil)
	req.Header.Set(RequestIDHeader, "client-id-42")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, "client-id-42", w.Header().Get(RequestIDHeader))
}

func TestRequestID_InvalidInboundReplaced(t *testing.T) {
	r := newEngine(New(&bytes.Buffer{}, "info", "json"))
	for _, bad := range []string{"has space", strings.Repeat("a", 200), "caf\xc3\xa9"} {
		req := httptest.NewRequest("GET", "/ok", nil)
		req.Header.Set(RequestIDHeader, bad)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		got := w.Header().Get(RequestIDHeader)
		assert.NotEqual(t, bad, got)
		_, err := uuid.Parse(got)
		assert.NoError(t, err)
	}
}

func TestContextHelpers(t *testing.T) {
	assert.Equal(t, "", RequestID(context.Background()))
	//nolint:staticcheck // deliberately nil
	assert.Equal(t, "", RequestID(nil))

	ctx := WithRequestID(context.Background(), "abc")
	assert.Equal(t, "abc", RequestID(ctx))

	var buf bytes.Buffer
	base := New(&buf, "info", "json")
	FromContext(ctx, base).Info("x")
	FromContext(context.Background(), base).Info("y")
	FromContext(ctx, nil) // must not panic
	lines := parseLines(t, &buf)
	require.Len(t, lines, 2)
	assert.Equal(t, "abc", lines[0]["request_id"])
	assert.NotContains(t, lines[1], "request_id")
}

func TestAccessLog_Fields(t *testing.T) {
	var buf bytes.Buffer
	r := newEngine(New(&buf, "info", "json"))

	req := httptest.NewRequest("POST", "/items/7?secret=hunter2", strings.NewReader(`{"password":"p"}`))
	req.Header.Set(RequestIDHeader, "rid-1")
	req.RemoteAddr = "10.1.2.3:5555"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code)

	lines := parseLines(t, &buf)
	require.Len(t, lines, 1)
	l := lines[0]
	assert.Equal(t, "http request", l["msg"])
	assert.Equal(t, "POST", l["method"])
	assert.Equal(t, "/items/7", l["path"])
	assert.NotContains(t, l, "route")
	assert.EqualValues(t, 201, l["status"])
	assert.Equal(t, "rid-1", l["request_id"])
	assert.NotContains(t, l, "client_ip")
	assert.NotContains(t, buf.String(), "10.1.2.3")
	assert.Contains(t, l, "latency")
	assert.NotContains(t, buf.String(), "hunter2")
	assert.NotContains(t, buf.String(), "password")
}

func TestAccessLog_Levels(t *testing.T) {
	var buf bytes.Buffer
	r := newEngine(New(&buf, "info", "json"))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/ok", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/missing", nil))
	lines := parseLines(t, &buf)
	require.Len(t, lines, 2)
	assert.Equal(t, "INFO", lines[0]["level"])
	assert.Equal(t, "WARN", lines[1]["level"])
	assert.EqualValues(t, 404, lines[1]["status"])
}

func TestRecovery_LogsPanicAndResponds500(t *testing.T) {
	var buf bytes.Buffer
	r := newEngine(New(&buf, "info", "json"))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Zero(t, w.Body.Len(), "response body must be empty like gin.Recovery()")

	lines := parseLines(t, &buf)
	require.Len(t, lines, 2)
	assert.Equal(t, "panic recovered", lines[0]["msg"])
	assert.Equal(t, "ERROR", lines[0]["level"])
	assert.Equal(t, "kaboom", lines[0]["panic"])
	assert.Contains(t, lines[0]["stack"], "goroutine")
	assert.Equal(t, w.Header().Get(RequestIDHeader), lines[0]["request_id"])
	assert.EqualValues(t, 500, lines[1]["status"])
	assert.Equal(t, "ERROR", lines[1]["level"])
}

func TestRecovery_BrokenPipeLogsWarnWithoutStack(t *testing.T) {
	var buf bytes.Buffer
	r := newEngine(New(&buf, "info", "json"))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/pipe", nil))

	assert.Zero(t, w.Body.Len())
	lines := parseLines(t, &buf)
	require.NotEmpty(t, lines)
	assert.Equal(t, "panic recovered", lines[0]["msg"])
	assert.Equal(t, "WARN", lines[0]["level"])
	assert.NotContains(t, lines[0], "stack")
}

func TestRecovery_ReRaisesErrAbortHandler(t *testing.T) {
	var buf bytes.Buffer
	r := newEngine(New(&buf, "info", "json"))

	w := httptest.NewRecorder()
	assert.PanicsWithValue(t, http.ErrAbortHandler, func() {
		r.ServeHTTP(w, httptest.NewRequest("GET", "/abort", nil))
	})
	assert.NotContains(t, buf.String(), "panic recovered")
}

func TestRecovery_PanicAfterResponseWritten(t *testing.T) {
	var buf bytes.Buffer
	r := newEngine(New(&buf, "info", "json"))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/partial", nil))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "partial", w.Body.String())
	assert.Contains(t, buf.String(), "panic recovered")
}
