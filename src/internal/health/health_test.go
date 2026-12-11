package health_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/health"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func get(t *testing.T, checker *health.Checker, path string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	checker.Register(router)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return rec, body
}

func TestLiveness(t *testing.T) {
	rec, body := get(t, health.New(), "/healthz")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "alive", body["status"])
}

func TestReadinessFollowsFlag(t *testing.T) {
	checker := health.New()

	rec, body := get(t, checker, "/readyz")
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "not_ready", body["status"])

	checker.SetReady(true)
	rec, body = get(t, checker, "/readyz")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "ready", body["status"])

	checker.SetReady(false)
	rec, _ = get(t, checker, "/readyz")
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

// TestHealthIsSanitized documents the response shape change: the former
// "process" object (owner, hostname, pid, go_version) is gone.
func TestHealthIsSanitized(t *testing.T) {
	rec, body := get(t, health.New(), "/health")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "healthy", body["status"])
	assert.Equal(t, "task-api-go", body["service"])
	assert.Contains(t, body, "version")
	assert.Contains(t, body, "timestamp")
	assert.Contains(t, body, "uptime")
	assert.NotContains(t, body, "process")
	for _, leak := range []string{"hostname", "owner", "pid", "go_version"} {
		assert.NotContains(t, rec.Body.String(), leak)
	}
}
