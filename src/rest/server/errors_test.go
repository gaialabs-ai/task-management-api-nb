package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestWriteServiceError_Mapping(t *testing.T) {
	notFound := &services.NotFoundError{Resource: "task", ID: "secret-id"}
	tests := []struct {
		name   string
		err    error
		status int
		code   string
		msg    string
	}{
		{"not found", notFound, 404, "NOT_FOUND", "task not found"},
		{"wrapped not found", fmt.Errorf("ctx: %w", notFound), 404, "NOT_FOUND", "task not found"},
		{"validation", &services.ValidationError{Field: "title", Message: "must not be blank"}, 400, "VALIDATION_ERROR", "Request validation failed"},
		{"unexpected", errors.New("db password=hunter2"), 500, "INTERNAL_ERROR", "An internal error occurred"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
			writeServiceError(c, tc.err)
			assert.Equal(t, tc.status, w.Code)
			resp := decode[models.ErrorResponse](t, w)
			assert.Equal(t, tc.code, resp.Error.Code)
			assert.Equal(t, tc.msg, resp.Error.Message)
			assert.NotContains(t, w.Body.String(), "hunter2")
			assert.NotContains(t, w.Body.String(), "secret-id")
		})
	}
}

func TestTranslateDecodeError_Fallbacks(t *testing.T) {
	status, d := translateDecodeError(errors.New("something odd"))
	assert.Equal(t, 400, status)
	assert.Equal(t, "body", d.Field)
	assert.Equal(t, "a different type", jsonTypeName(nil))
	for _, tc := range []struct {
		v    any
		want string
	}{{true, "boolean"}, {1, "integer"}, {1.5, "number"}, {"s", "string"}, {[]int{}, "array"}, {struct{}{}, "object"}, {map[string]int{}, "map"}, {time.Time{}, "RFC 3339 timestamp"}} {
		assert.Equal(t, tc.want, jsonTypeName(reflectType(tc.v)))
	}
}

func TestOversizeBodyValidationEnvelope(t *testing.T) {
	r, _ := newTestRouter()
	w := doRequest(r, http.MethodPost, "/api/v1/tasks", `{"title":"`+repeat("x", maxBodyBytes)+`"}`)
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	assert.Equal(t, "VALIDATION_ERROR", decode[models.ErrorResponse](t, w).Error.Code)
}

func TestErrorBodiesNeverEchoRawErrors(t *testing.T) {
	r, _ := newTestRouter()
	w := doRequest(r, http.MethodPost, "/api/v1/tasks", `{"title":`)
	assert.NotContains(t, w.Body.String(), "unexpected EOF")
	w = doRequest(r, http.MethodPost, "/api/v1/tasks", `{"title":5}`)
	assert.NotContains(t, w.Body.String(), "json: cannot unmarshal")
	assert.NotContains(t, w.Body.String(), "Key:")
	w = doRequest(r, http.MethodGet, "/api/v1/tasks?page_size=abc", "")
	assert.NotContains(t, w.Body.String(), "strconv")
}

func TestRoutes_NotFoundRoutesAndMethods(t *testing.T) {
	r, _ := newTestRouter()
	assert.Equal(t, 404, doRequest(r, http.MethodGet, "/nope", "").Code)
	assert.Equal(t, 404, doRequest(r, http.MethodPost, "/api/v1/tasks/stats", `{}`).Code)
}

func TestErrorShape_AllRoutes(t *testing.T) {
	r, _ := newTestRouter()
	task := mustCreate(t, r, `{"title":"x"}`)
	type call struct{ method, path, body string }
	calls := []call{
		{"GET", "/api/v1/tasks/" + missingID, ""},
		{"PUT", "/api/v1/tasks/" + missingID, `{"title":"x"}`},
		{"PATCH", "/api/v1/tasks/" + missingID + "/status", `{"status":"pending"}`},
		{"DELETE", "/api/v1/tasks/" + missingID, ""},
		{"GET", "/api/v1/tasks/" + missingID + "/comments", ""},
		{"POST", "/api/v1/tasks/" + missingID + "/comments", `{"author":"a","body":"b"}`},
		{"DELETE", "/api/v1/tasks/" + task.ID + "/comments/" + missingID, ""},
	}
	for _, c := range calls {
		w := doRequest(r, c.method, c.path, c.body)
		assert.Equal(t, 404, w.Code, c.method+" "+c.path)
		e := decode[models.ErrorResponse](t, w)
		assert.Equal(t, "NOT_FOUND", e.Error.Code)
		assert.NotContains(t, w.Body.String(), missingID)
		assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
	}
}
