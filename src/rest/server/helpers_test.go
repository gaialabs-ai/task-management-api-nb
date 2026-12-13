package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
)

const unknownUUID = "00000000-0000-4000-8000-000000000000"

func init() { gin.SetMode(gin.TestMode) }

// newTestRouter builds the full application router around a fresh service.
func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	return server.NewRouter(services.NewTaskService())
}

// do performs a request against the router. A string body is sent verbatim;
// any other non-nil body is JSON encoded.
func do(t *testing.T, r http.Handler, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	switch b := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v interface{}) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

// assertError checks status, the envelope code and, if field != "", that a
// detail names that field.
func assertError(t *testing.T, w *httptest.ResponseRecorder, status int, code, field string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d; body=%s", w.Code, status, w.Body.String())
	}
	var resp models.ErrorResponse
	decode(t, w, &resp)
	if resp.Error.Code != code {
		t.Fatalf("code = %q, want %q; body=%s", resp.Error.Code, code, w.Body.String())
	}
	if resp.Error.Message == "" {
		t.Fatalf("empty error message; body=%s", w.Body.String())
	}
	if field == "" {
		return
	}
	var details struct {
		Error struct {
			Details []models.FieldError `json:"details"`
		} `json:"error"`
	}
	decode(t, w, &details)
	for _, d := range details.Error.Details {
		if d.Field == field {
			return
		}
	}
	t.Fatalf("no detail for field %q; body=%s", field, w.Body.String())
}

// createTask creates a task and returns it.
func createTask(t *testing.T, r http.Handler, body interface{}) models.Task {
	t.Helper()
	w := do(t, r, http.MethodPost, "/api/v1/tasks", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("create task: status %d body %s", w.Code, w.Body.String())
	}
	var task models.Task
	decode(t, w, &task)
	return task
}

func repeat(s string, n int) string { return strings.Repeat(s, n) }
