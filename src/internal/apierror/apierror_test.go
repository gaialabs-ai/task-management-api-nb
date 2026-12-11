package apierror_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apierror"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type envelope struct {
	Error struct {
		Code    string                `json:"code"`
		Message string                `json:"message"`
		Details []apierror.FieldError `json:"details"`
	} `json:"error"`
}

// serve runs handlers for a GET / request on a fresh engine and decodes the
// error envelope.
func serve(t *testing.T, setup func(r *gin.Engine), method, path string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.HandleMethodNotAllowed = true
	setup(r)
	req := httptest.NewRequest(method, path, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	var env envelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env), "body: %s", rec.Body.String())
	return rec, env
}

func TestConstructors(t *testing.T) {
	tests := []struct {
		name       string
		err        *apierror.Error
		wantStatus int
		wantCode   string
	}{
		{name: "not found", err: apierror.NotFound("missing"), wantStatus: http.StatusNotFound, wantCode: "NOT_FOUND"},
		{name: "validation", err: apierror.Validation("bad"), wantStatus: http.StatusBadRequest, wantCode: "VALIDATION_ERROR"},
		{name: "bad request", err: apierror.BadRequest("bad"), wantStatus: http.StatusBadRequest, wantCode: "BAD_REQUEST"},
		{name: "malformed json", err: apierror.MalformedJSON("bad"), wantStatus: http.StatusBadRequest, wantCode: "INVALID_JSON"},
		{name: "method not allowed", err: apierror.MethodNotAllowed("bad"), wantStatus: http.StatusMethodNotAllowed, wantCode: "METHOD_NOT_ALLOWED"},
		{name: "internal", err: apierror.Internal(errors.New("boom")), wantStatus: http.StatusInternalServerError, wantCode: "INTERNAL_ERROR"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantStatus, tc.err.Status)
			assert.Equal(t, tc.wantCode, tc.err.Code)
			assert.NotEmpty(t, tc.err.Error())
		})
	}
}

func TestErrorImplementsErrorAndUnwrap(t *testing.T) {
	cause := errors.New("db down")
	var err error = apierror.Internal(cause)

	var apiErr *apierror.Error
	require.True(t, errors.As(fmt.Errorf("wrapped: %w", err), &apiErr))
	assert.True(t, errors.Is(err, cause))
	assert.NotContains(t, apiErr.Message, "db down")
}

func TestWrite(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantCode    string
		wantMessage string
		wantDetails []apierror.FieldError
	}{
		{
			name:        "not found",
			err:         apierror.NotFound("task with ID 1 not found"),
			wantStatus:  http.StatusNotFound,
			wantCode:    "NOT_FOUND",
			wantMessage: "task with ID 1 not found",
			wantDetails: []apierror.FieldError{},
		},
		{
			name:        "validation with details",
			err:         apierror.Validation("invalid", apierror.FieldError{Field: "title", Message: "is required"}),
			wantStatus:  http.StatusBadRequest,
			wantCode:    "VALIDATION_ERROR",
			wantMessage: "invalid",
			wantDetails: []apierror.FieldError{{Field: "title", Message: "is required"}},
		},
		{
			name:        "wrapped typed error",
			err:         fmt.Errorf("context: %w", apierror.NotFound("gone")),
			wantStatus:  http.StatusNotFound,
			wantCode:    "NOT_FOUND",
			wantMessage: "gone",
			wantDetails: []apierror.FieldError{},
		},
		{
			name:        "unknown error does not leak",
			err:         errors.New("secret database password"),
			wantStatus:  http.StatusInternalServerError,
			wantCode:    "INTERNAL_ERROR",
			wantMessage: "an internal error occurred",
			wantDetails: []apierror.FieldError{},
		},
		{
			name:        "nil error is internal",
			err:         nil,
			wantStatus:  http.StatusInternalServerError,
			wantCode:    "INTERNAL_ERROR",
			wantMessage: "an internal error occurred",
			wantDetails: []apierror.FieldError{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec, env := serve(t, func(r *gin.Engine) {
				r.GET("/", func(c *gin.Context) { apierror.Write(c, tc.err) })
			}, http.MethodGet, "/")

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")
			assert.Equal(t, tc.wantCode, env.Error.Code)
			assert.Equal(t, tc.wantMessage, env.Error.Message)
			assert.Equal(t, tc.wantDetails, env.Error.Details)
			assert.NotContains(t, rec.Body.String(), "secret")
			assert.Contains(t, rec.Body.String(), `"details":`)
		})
	}
}

func TestNoRoute(t *testing.T) {
	rec, env := serve(t, func(r *gin.Engine) { r.NoRoute(apierror.NoRoute) }, http.MethodGet, "/missing")
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "NOT_FOUND", env.Error.Code)
}

func TestNoMethod(t *testing.T) {
	rec, env := serve(t, func(r *gin.Engine) {
		r.NoMethod(apierror.NoMethod)
		r.GET("/only-get", func(c *gin.Context) { c.Status(http.StatusOK) })
	}, http.MethodPost, "/only-get")
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	assert.Equal(t, "METHOD_NOT_ALLOWED", env.Error.Code)
}

func TestRecovery(t *testing.T) {
	rec, env := serve(t, func(r *gin.Engine) {
		r.Use(apierror.Recovery())
		r.GET("/boom", func(c *gin.Context) { panic("kaboom secret") })
	}, http.MethodGet, "/boom")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Equal(t, "INTERNAL_ERROR", env.Error.Code)
	assert.NotContains(t, rec.Body.String(), "kaboom")
}

func newValidator(t *testing.T) *validator.Validate {
	t.Helper()
	v := validator.New()
	v.SetTagName("binding")
	require.NoError(t, apierror.RegisterValidators(v))
	return v
}

func TestEnumValidators(t *testing.T) {
	v := newValidator(t)

	tests := []struct {
		name  string
		tag   string
		value any
		valid bool
	}{
		{name: "status pending", tag: "task_status", value: models.TaskStatusPending, valid: true},
		{name: "status in_progress", tag: "task_status", value: models.TaskStatusInProgress, valid: true},
		{name: "status completed", tag: "task_status", value: models.TaskStatusCompleted, valid: true},
		{name: "status cancelled", tag: "task_status", value: models.TaskStatusCancelled, valid: true},
		{name: "status on_hold", tag: "task_status", value: models.TaskStatusOnHold, valid: true},
		{name: "status plain string", tag: "task_status", value: "pending", valid: true},
		{name: "status unknown", tag: "task_status", value: models.TaskStatus("done"), valid: false},
		{name: "status empty", tag: "task_status", value: models.TaskStatus(""), valid: false},
		{name: "status wrong case", tag: "task_status", value: models.TaskStatus("PENDING"), valid: false},
		{name: "status non-string", tag: "task_status", value: 5, valid: false},
		{name: "priority low", tag: "task_priority", value: models.TaskPriorityLow, valid: true},
		{name: "priority medium", tag: "task_priority", value: models.TaskPriorityMedium, valid: true},
		{name: "priority high", tag: "task_priority", value: models.TaskPriorityHigh, valid: true},
		{name: "priority critical", tag: "task_priority", value: models.TaskPriorityCritical, valid: true},
		{name: "priority unknown", tag: "task_priority", value: models.TaskPriority("urgent"), valid: false},
		{name: "priority empty", tag: "task_priority", value: models.TaskPriority(""), valid: false},
		{name: "sort created_at_asc", tag: "sort_order", value: models.SortOrderCreatedAtAsc, valid: true},
		{name: "sort created_at_desc", tag: "sort_order", value: models.SortOrderCreatedAtDesc, valid: true},
		{name: "sort due_date_asc", tag: "sort_order", value: models.SortOrderDueDateAsc, valid: true},
		{name: "sort due_date_desc", tag: "sort_order", value: models.SortOrderDueDateDesc, valid: true},
		{name: "sort priority_asc", tag: "sort_order", value: models.SortOrderPriorityAsc, valid: true},
		{name: "sort priority_desc", tag: "sort_order", value: models.SortOrderPriorityDesc, valid: true},
		{name: "sort unknown", tag: "sort_order", value: models.SortOrder("sideways"), valid: false},
		{name: "sort empty", tag: "sort_order", value: models.SortOrder(""), valid: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := v.Var(tc.value, tc.tag)
			if tc.valid {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

type sampleRequest struct {
	Title    string              `json:"title" binding:"required,min=2,max=5"`
	Status   models.TaskStatus   `json:"status" binding:"omitempty,task_status"`
	Priority models.TaskPriority `json:"priority" binding:"omitempty,task_priority"`
	Sort     models.SortOrder    `form:"sort_order" binding:"omitempty,sort_order"`
	Page     int                 `form:"page_size" binding:"min=1,max=100"`
	Tags     []string            `json:"tags" binding:"max=2"`
}

func TestFieldErrorsTranslation(t *testing.T) {
	v := newValidator(t)

	tests := []struct {
		name string
		in   sampleRequest
		want []apierror.FieldError
	}{
		{
			name: "valid",
			in:   sampleRequest{Title: "abc", Page: 1},
		},
		{
			name: "valid optional enums",
			in:   sampleRequest{Title: "abc", Status: models.TaskStatusOnHold, Priority: models.TaskPriorityLow, Sort: models.SortOrderPriorityAsc, Page: 10},
		},
		{
			name: "required and numeric min",
			in:   sampleRequest{},
			want: []apierror.FieldError{
				{Field: "title", Message: "is required"},
				{Field: "page_size", Message: "must be at least 1"},
			},
		},
		{
			name: "string length",
			in:   sampleRequest{Title: "a", Page: 1},
			want: []apierror.FieldError{{Field: "title", Message: "must be at least 2 characters long"}},
		},
		{
			name: "string max",
			in:   sampleRequest{Title: "abcdef", Page: 1},
			want: []apierror.FieldError{{Field: "title", Message: "must be at most 5 characters long"}},
		},
		{
			name: "numeric max",
			in:   sampleRequest{Title: "abc", Page: 101},
			want: []apierror.FieldError{{Field: "page_size", Message: "must be at most 100"}},
		},
		{
			name: "slice max",
			in:   sampleRequest{Title: "abc", Page: 1, Tags: []string{"a", "b", "c"}},
			want: []apierror.FieldError{{Field: "tags", Message: "must contain at most 2 items"}},
		},
		{
			name: "enums",
			in:   sampleRequest{Title: "abc", Page: 1, Status: "x", Priority: "y", Sort: "z"},
			want: []apierror.FieldError{
				{Field: "status", Message: "must be one of: pending, in_progress, completed, cancelled, on_hold"},
				{Field: "priority", Message: "must be one of: low, medium, high, critical"},
				{Field: "sort_order", Message: "must be one of: created_at_asc, created_at_desc, due_date_asc, due_date_desc, priority_asc, priority_desc"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := v.Struct(tc.in)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			var verrs validator.ValidationErrors
			require.True(t, errors.As(err, &verrs))
			assert.Equal(t, tc.want, apierror.FieldErrors(verrs))

			apiErr := apierror.FromBindError(err)
			assert.Equal(t, "VALIDATION_ERROR", apiErr.Code)
			assert.Equal(t, http.StatusBadRequest, apiErr.Status)
			assert.Equal(t, tc.want, apiErr.Details)
		})
	}
}

func TestFromBindErrorNonValidation(t *testing.T) {
	var target struct {
		Title string `json:"title"`
	}

	tests := []struct {
		name       string
		body       string
		wantFields []string
	}{
		{name: "empty", body: ``},
		{name: "syntax", body: `{oops`},
		{name: "truncated", body: `{"title":`},
		{name: "wrong type", body: `{"title": 5}`, wantFields: []string{"title"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := json.Unmarshal([]byte(tc.body), &target)
			require.Error(t, err)

			apiErr := apierror.FromBindError(err)
			assert.Equal(t, "INVALID_JSON", apiErr.Code)
			assert.Equal(t, http.StatusBadRequest, apiErr.Status)
			var fields []string
			for _, d := range apiErr.Details {
				fields = append(fields, d.Field)
			}
			assert.Equal(t, tc.wantFields, fields)
		})
	}

	apiErr := apierror.FromBindError(errors.New("something else"))
	assert.Equal(t, "INVALID_JSON", apiErr.Code)
}

func TestFromQueryError(t *testing.T) {
	v := newValidator(t)
	err := v.Struct(sampleRequest{Title: "abc", Page: 1, Sort: "bad"})
	apiErr := apierror.FromQueryError(err)
	assert.Equal(t, "VALIDATION_ERROR", apiErr.Code)
	require.Len(t, apiErr.Details, 1)
	assert.Equal(t, "sort_order", apiErr.Details[0].Field)

	apiErr = apierror.FromQueryError(errors.New("strconv failure"))
	assert.Equal(t, "VALIDATION_ERROR", apiErr.Code)
	assert.Empty(t, apiErr.Details)
}

func TestRegisterGinValidatorsIsIdempotent(t *testing.T) {
	assert.NotPanics(t, func() {
		apierror.RegisterGinValidators()
		apierror.RegisterGinValidators()
	})
}
