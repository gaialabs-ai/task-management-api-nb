package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newLoggedRouter(t *testing.T) (*gin.Engine, *bytes.Buffer) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	buf := &bytes.Buffer{}
	logger := logging.New(buf, "debug", "json")
	r := gin.New()
	r.Use(logging.RequestIDMiddleware(), logging.AccessLogMiddleware(logger), logging.RecoveryMiddleware(logger), server.CORSMiddleware())
	ts := services.NewTaskService(services.WithLogger(logger))
	server.NewHandler(ts, server.WithLogger(logger)).RegisterRoutes(r)
	buf.Reset() // drop seed-data logs
	return r, buf
}

func readLogLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		m := map[string]any{}
		require.NoError(t, json.Unmarshal([]byte(l), &m), l)
		out = append(out, m)
	}
	return out
}

func findLog(lines []map[string]any, msg string) map[string]any {
	for _, l := range lines {
		if l["msg"] == msg {
			return l
		}
	}
	return nil
}

func logDo(r http.Handler, method, path, body, rid string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if rid != "" {
		req.Header.Set(logging.RequestIDHeader, rid)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestLogging_Health(t *testing.T) {
	r, buf := newLoggedRouter(t)
	w := logDo(r, "GET", "/health", "", "")
	require.Equal(t, 200, w.Code)

	lines := readLogLines(t, buf)
	require.Len(t, lines, 1)
	assert.Equal(t, "http request", lines[0]["msg"])
	assert.Equal(t, "/health", lines[0]["path"])
	assert.Equal(t, w.Header().Get(logging.RequestIDHeader), lines[0]["request_id"])
	assert.NotEmpty(t, lines[0]["request_id"])
}

func TestLogging_TaskLifecycleBusinessEvents(t *testing.T) {
	r, buf := newLoggedRouter(t)

	w := logDo(r, "POST", "/api/v1/tasks", `{"title":"Secret title","description":"Secret body"}`, "rid-create")
	require.Equal(t, 201, w.Code)
	var task struct{ ID string }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))

	logDo(r, "PUT", "/api/v1/tasks/"+task.ID, `{"title":"x"}`, "rid-update")
	logDo(r, "PATCH", "/api/v1/tasks/"+task.ID+"/status", `{"status":"completed"}`, "rid-status")
	w = logDo(r, "POST", "/api/v1/tasks/"+task.ID+"/comments", `{"author":"a","body":"Secret comment"}`, "rid-cadd")
	require.Equal(t, 201, w.Code)
	var c struct{ ID string }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &c))
	logDo(r, "DELETE", "/api/v1/tasks/"+task.ID+"/comments/"+c.ID, "", "rid-cdel")
	logDo(r, "DELETE", "/api/v1/tasks/"+task.ID, "", "rid-del")

	lines := readLogLines(t, buf)
	for msg, rid := range map[string]string{
		"task created": "rid-create", "task updated": "rid-update", "task status changed": "rid-status",
		"comment added": "rid-cadd", "comment deleted": "rid-cdel", "task deleted": "rid-del",
	} {
		l := findLog(lines, msg)
		require.NotNil(t, l, msg)
		assert.Equal(t, rid, l["request_id"], msg)
		assert.Equal(t, task.ID, l["task_id"], msg)
		assert.Equal(t, "INFO", l["level"], msg)
	}
	assert.Equal(t, c.ID, findLog(lines, "comment added")["comment_id"])
	assert.Equal(t, "completed", findLog(lines, "task status changed")["status"])

	// Service-level debug events are emitted too.
	assert.NotNil(t, findLog(lines, "task stored"))

	// No bodies leak into logs.
	assert.NotContains(t, buf.String(), "Secret")
}

func TestLogging_DoesNotAlterResponses(t *testing.T) {
	r, _ := newLoggedRouter(t)
	w := logDo(r, "GET", "/api/v1/tasks/nope", "", "")
	assert.Equal(t, 404, w.Code)
	assert.JSONEq(t, `{"error":{"code":"NOT_FOUND","message":"task with ID nope not found"}}`, w.Body.String())
}
