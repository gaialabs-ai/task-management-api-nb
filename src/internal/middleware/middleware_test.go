package middleware_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apierror"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newRouter(buf *bytes.Buffer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewJSONHandler(buf, nil))
	router := gin.New()
	router.Use(middleware.RequestID(), middleware.AccessLog(logger), apierror.Recovery())
	router.GET("/ok", func(c *gin.Context) { c.String(http.StatusOK, middleware.GetRequestID(c)) })
	router.GET("/boom", func(c *gin.Context) { panic("boom") })
	return router
}

func serve(router *gin.Engine, path, id string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if id != "" {
		req.Header.Set(middleware.RequestIDHeader, id)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func logRecord(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var rec map[string]any
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &rec), buf.String())
	return rec
}

func TestRequestIDGeneratedAndEchoed(t *testing.T) {
	var buf bytes.Buffer
	rec := serve(newRouter(&buf), "/ok", "")
	id := rec.Header().Get(middleware.RequestIDHeader)
	assert.NotEmpty(t, id)
	assert.Equal(t, id, rec.Body.String())
	assert.Equal(t, id, logRecord(t, &buf)["request_id"])
}

func TestRequestIDPropagated(t *testing.T) {
	var buf bytes.Buffer
	rec := serve(newRouter(&buf), "/ok", "client-id-123")
	assert.Equal(t, "client-id-123", rec.Header().Get(middleware.RequestIDHeader))
	assert.Equal(t, "client-id-123", logRecord(t, &buf)["request_id"])
}

func TestInvalidRequestIDReplaced(t *testing.T) {
	var buf bytes.Buffer
	rec := serve(newRouter(&buf), "/ok", "has space")
	assert.NotEqual(t, "has space", rec.Header().Get(middleware.RequestIDHeader))
	assert.NotEmpty(t, rec.Header().Get(middleware.RequestIDHeader))
}

func TestAccessLogFields(t *testing.T) {
	var buf bytes.Buffer
	serve(newRouter(&buf), "/ok", "abc")
	rec := logRecord(t, &buf)
	assert.Equal(t, "GET", rec["method"])
	assert.Equal(t, "/ok", rec["path"])
	assert.EqualValues(t, 200, rec["status"])
	assert.Contains(t, rec, "latency")
	assert.Equal(t, "INFO", rec["level"])
}

func TestNotFoundLoggedAsWarn(t *testing.T) {
	var buf bytes.Buffer
	rec := serve(newRouter(&buf), "/missing", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
	got := logRecord(t, &buf)
	assert.EqualValues(t, 404, got["status"])
	assert.Equal(t, "WARN", got["level"])
}

func TestPanicPathKeepsRequestID(t *testing.T) {
	var buf bytes.Buffer
	rec := serve(newRouter(&buf), "/boom", "panic-id")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Equal(t, "panic-id", rec.Header().Get(middleware.RequestIDHeader))
	got := logRecord(t, &buf)
	assert.EqualValues(t, 500, got["status"])
	assert.Equal(t, "panic-id", got["request_id"])
	assert.Equal(t, "ERROR", got["level"])
}

func TestParseLevel(t *testing.T) {
	assert.Equal(t, slog.LevelDebug, middleware.ParseLevel("debug"))
	assert.Equal(t, slog.LevelWarn, middleware.ParseLevel("WARN"))
	assert.Equal(t, slog.LevelInfo, middleware.ParseLevel(""))
	assert.Equal(t, slog.LevelInfo, middleware.ParseLevel("nonsense"))
}
