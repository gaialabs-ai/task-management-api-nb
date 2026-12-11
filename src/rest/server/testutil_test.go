package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/health"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// unknownUUID is a well-formed UUID that no task or comment uses.
const unknownUUID = "00000000-0000-4000-8000-000000000000"

// newTestRouter builds the full router against a fresh in-memory service
// (which is seeded with two sample tasks).
func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := server.NewRouter(services.NewTaskService())
	health.New().Register(router)
	return router
}

// do performs a request against the router. body may be empty for no body.
func do(t *testing.T, router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// decodeMap decodes the response body as a JSON object.
func decodeMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), "body: %s", rec.Body.String())
	return out
}

// errorEnvelope asserts the response uses the standard error envelope and
// returns its inner object.
func errorEnvelope(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	body := decodeMap(t, rec)
	inner, ok := body["error"].(map[string]any)
	require.True(t, ok, "expected error envelope, got: %s", rec.Body.String())
	require.Contains(t, inner, "code")
	require.Contains(t, inner, "message")
	require.Contains(t, inner, "details")
	return inner
}

// detailFields returns the field names listed in an error's details.
func detailFields(t *testing.T, inner map[string]any) []string {
	t.Helper()
	raw, ok := inner["details"].([]any)
	require.True(t, ok, "details should be an array: %v", inner["details"])
	fields := make([]string, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		require.True(t, ok)
		fields = append(fields, m["field"].(string))
	}
	return fields
}

// sampleTaskID returns the ID of one of the seeded tasks.
func sampleTaskID(t *testing.T, router http.Handler) string {
	t.Helper()
	rec := do(t, router, http.MethodGet, "/api/v1/tasks", "")
	require.Equal(t, http.StatusOK, rec.Code)
	tasks, ok := decodeMap(t, rec)["tasks"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, tasks)
	return tasks[0].(map[string]any)["id"].(string)
}

// createTask creates a task and returns its decoded body.
func createTask(t *testing.T, router http.Handler, body string) map[string]any {
	t.Helper()
	rec := do(t, router, http.MethodPost, "/api/v1/tasks", body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeMap(t, rec)
}
