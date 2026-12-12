package logging_test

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
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// syncBuffer is a goroutine-safe bytes.Buffer.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newTestLogger(buf *syncBuffer) *slog.Logger {
	return logging.NewLogger(buf, logging.Config{Level: slog.LevelDebug, Format: logging.FormatJSON})
}

func records(t *testing.T, buf *syncBuffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &m), "line: %s", line)
		out = append(out, m)
	}
	return out
}

func findRecord(t *testing.T, buf *syncBuffer, msg string) map[string]any {
	t.Helper()
	for _, r := range records(t, buf) {
		if r["msg"] == msg {
			return r
		}
	}
	require.FailNow(t, "log record not found", msg)
	return nil
}

func newEngine(logger *slog.Logger) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(logging.Middleware(logger))
	r.Use(logging.Recovery())
	return r
}

func serve(r http.Handler, method, target, body string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestMiddleware_LogsRequestFields(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	r.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })

	w := serve(r, http.MethodGet, "/ping?secret=hunter2&q=needle", "", nil)
	require.Equal(t, http.StatusOK, w.Code)

	rec := findRecord(t, buf, "http request")
	assert.Equal(t, "INFO", rec["level"])
	assert.Equal(t, "GET", rec["method"])
	assert.Equal(t, "/ping", rec["path"])
	assert.EqualValues(t, 200, rec["status"])
	latency, ok := rec["latency"].(float64)
	require.True(t, ok, "latency should be numeric: %v", rec["latency"])
	assert.GreaterOrEqual(t, latency, float64(0))
	assert.Equal(t, w.Header().Get("X-Request-ID"), rec["request_id"])
	assert.NotEmpty(t, rec["request_id"])

	assert.NotContains(t, buf.String(), "hunter2")
	assert.NotContains(t, buf.String(), "needle")
	assert.NotContains(t, buf.String(), "secret=")
}

func TestMiddleware_LevelByStatus(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	r.GET("/missing", func(c *gin.Context) { c.Status(http.StatusNotFound) })

	serve(r, http.MethodGet, "/missing", "", nil)
	serve(r, http.MethodGet, "/no-such-route", "", nil)

	recs := records(t, buf)
	require.Len(t, recs, 2)
	for _, rec := range recs {
		assert.Equal(t, "WARN", rec["level"])
		assert.EqualValues(t, 404, rec["status"])
	}
}

func TestMiddleware_PropagatesSuppliedRequestID(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w := serve(r, http.MethodGet, "/ping", "", map[string]string{"X-Request-ID": "client-supplied-42"})

	assert.Equal(t, "client-supplied-42", w.Header().Get("X-Request-ID"))
	assert.Equal(t, "client-supplied-42", findRecord(t, buf, "http request")["request_id"])
}

func TestMiddleware_GeneratesRequestIDWhenAbsent(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w1 := serve(r, http.MethodGet, "/ping", "", nil)
	w2 := serve(r, http.MethodGet, "/ping", "", nil)

	id1, id2 := w1.Header().Get("X-Request-ID"), w2.Header().Get("X-Request-ID")
	_, err := uuid.Parse(id1)
	assert.NoError(t, err, "generated id should be a uuid: %q", id1)
	_, err = uuid.Parse(id2)
	assert.NoError(t, err)
	assert.NotEqual(t, id1, id2)
}

func TestMiddleware_ReplacesUnsafeRequestID(t *testing.T) {
	cases := map[string]string{
		"control chars": "bad\x01id",
		"space":         "has space",
		"too long":      strings.Repeat("a", 129),
	}
	for name, supplied := range cases {
		t.Run(name, func(t *testing.T) {
			buf := &syncBuffer{}
			r := newEngine(newTestLogger(buf))
			r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })

			w := serve(r, http.MethodGet, "/ping", "", map[string]string{"X-Request-ID": supplied})
			got := w.Header().Get("X-Request-ID")
			assert.NotEqual(t, supplied, got)
			_, err := uuid.Parse(got)
			assert.NoError(t, err)
		})
	}
}

func TestMiddleware_LoggerAvailableInHandler(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	var ctxRequestID, ginRequestID string
	r.GET("/ping", func(c *gin.Context) {
		ctx := c.Request.Context()
		ctxRequestID = logging.RequestID(ctx)
		if v, ok := c.Get(logging.GinRequestIDKey); ok {
			ginRequestID, _ = v.(string)
		}
		logging.FromContext(ctx).Info("from context")
		logging.FromGin(c).Info("from gin")
		c.Status(http.StatusNoContent)
	})

	w := serve(r, http.MethodGet, "/ping", "", map[string]string{"X-Request-ID": "rid-1"})
	require.Equal(t, http.StatusNoContent, w.Code)

	assert.Equal(t, "rid-1", ctxRequestID)
	assert.Equal(t, "rid-1", ginRequestID)
	assert.Equal(t, "rid-1", findRecord(t, buf, "from context")["request_id"])
	assert.Equal(t, "rid-1", findRecord(t, buf, "from gin")["request_id"])
}

func TestFromGin_FallsBackWithoutMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	assert.Same(t, slog.Default(), logging.FromGin(c))
}

func TestMiddleware_DoesNotLogBodies(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	r.POST("/echo", func(c *gin.Context) {
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(c.Request.Body)
		c.String(http.StatusCreated, "response-"+b.String())
	})

	const secret = "DISTINCTIVE-BODY-CONTENT-9f3a"
	w := serve(r, http.MethodPost, "/echo", `{"description":"`+secret+`"}`, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusCreated, w.Code)
	require.Contains(t, w.Body.String(), secret)

	assert.NotContains(t, buf.String(), secret)
}

func TestRecovery_LogsPanicAndReturnsEnvelope(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	r.GET("/boom", func(c *gin.Context) { panic("kaboom-marker") })

	w := serve(r, http.MethodGet, "/boom", "", map[string]string{"X-Request-ID": "rid-panic"})

	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
	var resp models.ErrorResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), w.Body.String())
	assert.Equal(t, "INTERNAL_ERROR", resp.Error.Code)
	assert.NotEmpty(t, resp.Error.Message)
	assert.NotContains(t, w.Body.String(), "kaboom-marker")
	assert.Equal(t, "rid-panic", w.Header().Get("X-Request-ID"))

	rec := findRecord(t, buf, "panic recovered")
	assert.Equal(t, "ERROR", rec["level"])
	assert.Equal(t, "rid-panic", rec["request_id"])
	assert.Equal(t, "kaboom-marker", rec["panic"])
	assert.NotEmpty(t, rec["stack"])

	access := findRecord(t, buf, "http request")
	assert.EqualValues(t, 500, access["status"])
	assert.Equal(t, "ERROR", access["level"])
	assert.Equal(t, "rid-panic", access["request_id"])
}

func TestRecovery_RuntimeErrorPanic(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	r.GET("/idx", func(c *gin.Context) {
		var s []int
		i := -1
		_ = s[i+0:]
	})

	w := serve(r, http.MethodGet, "/idx", "", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Equal(t, "ERROR", findRecord(t, buf, "panic recovered")["level"])
}

func TestMiddleware_ConcurrentRequestsKeepOwnRequestID(t *testing.T) {
	buf := &syncBuffer{}
	r := newEngine(newTestLogger(buf))
	r.GET("/ping", func(c *gin.Context) {
		logging.FromContext(c.Request.Context()).Info("in handler")
		c.Status(http.StatusNoContent)
	})

	const n = 50
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			serve(r, http.MethodGet, "/ping", "", nil)
		}()
	}
	wg.Wait()

	handlerIDs := map[string]bool{}
	accessIDs := map[string]bool{}
	for _, rec := range records(t, buf) {
		id, _ := rec["request_id"].(string)
		switch rec["msg"] {
		case "in handler":
			handlerIDs[id] = true
		case "http request":
			accessIDs[id] = true
		}
	}
	assert.Len(t, handlerIDs, n)
	assert.Equal(t, handlerIDs, accessIDs)
}

func TestMiddleware_NilLoggerUsesDefault(t *testing.T) {
	r := newEngine(nil)
	r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	w := serve(r, http.MethodGet, "/ping", "", nil)
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.NotEmpty(t, w.Header().Get("X-Request-ID"))
}
