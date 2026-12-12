package server_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newLoggedRouter(buf *lockedBuffer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := logging.NewLogger(buf, logging.Config{Level: slog.LevelDebug, Format: logging.FormatJSON})
	return server.NewRouter(services.NewTaskService(), logger)
}

func logLines(t *testing.T, buf *lockedBuffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &m), line)
		out = append(out, m)
	}
	return out
}

func doWithHeader(r http.Handler, method, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestLogging_RequestIDHeaderAndAccessLog(t *testing.T) {
	buf := &lockedBuffer{}
	r := newLoggedRouter(buf)

	w := doWithHeader(r, http.MethodGet, "/api/v1/tasks?status=pending&assigned_to=zed-private", "", map[string]string{"X-Request-ID": "router-rid-1"})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "router-rid-1", w.Header().Get("X-Request-ID"))

	var access, svc map[string]any
	for _, rec := range logLines(t, buf) {
		switch rec["msg"] {
		case "http request":
			access = rec
		case "tasks listed":
			svc = rec
		}
	}
	require.NotNil(t, access)
	assert.Equal(t, "GET", access["method"])
	assert.Equal(t, "/api/v1/tasks", access["path"])
	assert.EqualValues(t, 200, access["status"])
	assert.Contains(t, access, "latency")
	assert.Equal(t, "router-rid-1", access["request_id"])

	// service logs share the request id via context propagation
	require.NotNil(t, svc, "service should log via context logger")
	assert.Equal(t, "router-rid-1", svc["request_id"])

	assert.NotContains(t, buf.String(), "zed-private")
}

func TestLogging_GeneratedRequestID(t *testing.T) {
	buf := &lockedBuffer{}
	r := newLoggedRouter(buf)
	w := doWithHeader(r, http.MethodGet, "/health", "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotEmpty(t, w.Header().Get("X-Request-ID"))
}

func TestLogging_NoBodyOrDescriptionLeaks(t *testing.T) {
	buf := &lockedBuffer{}
	r := newLoggedRouter(buf)

	const (
		desc    = "DISTINCTIVE-DESCRIPTION-b7e41c"
		title   = "DISTINCTIVE-TITLE-0f9a22"
		comment = "DISTINCTIVE-COMMENT-4d6e88"
		newDesc = "DISTINCTIVE-UPDATED-DESC-91ab3f"
		search  = "DISTINCTIVE-SEARCH-5c7d10"
	)

	w := doWithHeader(r, http.MethodPost, "/api/v1/tasks", `{"title":"`+title+`","description":"`+desc+`","priority":"high"}`, nil)
	require.Equal(t, http.StatusCreated, w.Code)
	var task models.Task
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &task))

	w = doWithHeader(r, http.MethodPut, "/api/v1/tasks/"+task.ID, `{"description":"`+newDesc+`"}`, nil)
	require.Equal(t, http.StatusOK, w.Code)
	w = doWithHeader(r, http.MethodPatch, "/api/v1/tasks/"+task.ID+"/status", `{"status":"in_progress"}`, nil)
	require.Equal(t, http.StatusOK, w.Code)
	w = doWithHeader(r, http.MethodPost, "/api/v1/tasks/"+task.ID+"/comments", `{"author":"someone","body":"`+comment+`"}`, nil)
	require.Equal(t, http.StatusCreated, w.Code)
	w = doWithHeader(r, http.MethodGet, "/api/v1/tasks/"+task.ID+"/comments", "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	w = doWithHeader(r, http.MethodGet, "/api/v1/tasks/search?q="+search, "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	// invalid body (validation error) must not be echoed either
	w = doWithHeader(r, http.MethodPost, "/api/v1/tasks", `{"title":"","description":"`+desc+`-invalid"}`, nil)
	require.Equal(t, http.StatusBadRequest, w.Code)
	w = doWithHeader(r, http.MethodDelete, "/api/v1/tasks/"+task.ID, "", nil)
	require.Equal(t, http.StatusNoContent, w.Code)

	out := buf.String()
	require.NotEmpty(t, out)
	for _, secret := range []string{desc, title, comment, newDesc, search, "someone"} {
		assert.NotContains(t, out, secret)
	}
	// ...but ids and counts are logged by the services
	assert.Contains(t, out, task.ID)
	assert.Contains(t, out, `"msg":"task created"`)
	assert.Contains(t, out, `"msg":"comment added"`)
}

func TestLogging_PanicRecoveredAndLogged(t *testing.T) {
	buf := &lockedBuffer{}
	r := newLoggedRouter(buf)

	// Negative page token currently panics inside the service (pinned by the
	// characterization tests); recovery must log it and keep the envelope.
	w := doWithHeader(r, http.MethodGet, "/api/v1/tasks?page_token=-1", "", map[string]string{"X-Request-ID": "rid-panic-router"})
	require.Equal(t, http.StatusInternalServerError, w.Code)
	var resp models.ErrorResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), w.Body.String())
	assert.Equal(t, "INTERNAL_ERROR", resp.Error.Code)
	assert.NotEmpty(t, resp.Error.Message)

	var rec, access map[string]any
	for _, l := range logLines(t, buf) {
		switch l["msg"] {
		case "panic recovered":
			rec = l
		case "http request":
			access = l
		}
	}
	require.NotNil(t, rec)
	assert.Equal(t, "ERROR", rec["level"])
	assert.Equal(t, "rid-panic-router", rec["request_id"])
	require.NotNil(t, access)
	assert.EqualValues(t, 500, access["status"])
}

func TestLogging_NilLoggerAccepted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := server.NewRouter(services.NewTaskService(), nil)
	w := doWithHeader(r, http.MethodGet, "/health", "", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestLogging_ConcurrentRequestsRaceSafe(t *testing.T) {
	buf := &lockedBuffer{}
	r := newLoggedRouter(buf)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			doWithHeader(r, http.MethodPost, "/api/v1/tasks", `{"title":"t"}`, nil)
			doWithHeader(r, http.MethodGet, "/api/v1/tasks", "", nil)
		}()
	}
	wg.Wait()
	assert.NotEmpty(t, logLines(t, buf))
}
