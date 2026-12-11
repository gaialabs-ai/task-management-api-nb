package apierror

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
)

type errorBody struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Details []FieldError `json:"details"`
}

type envelope struct {
	Error errorBody `json:"error"`
}

// Write renders err as the JSON error envelope and aborts the request. Errors
// that are not (or do not wrap) an *Error are reported as a generic 500
// INTERNAL_ERROR without leaking their message; they are attached to the gin
// context so the logger can see them.
func Write(c *gin.Context, err error) {
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr == nil {
		apiErr = Internal(err)
	}

	if apiErr.Status >= http.StatusInternalServerError {
		if apiErr.cause != nil {
			_ = c.Error(apiErr.cause)
		}
	}

	details := apiErr.Details
	if details == nil {
		details = []FieldError{}
	}

	c.AbortWithStatusJSON(apiErr.Status, envelope{
		Error: errorBody{
			Code:    apiErr.Code,
			Message: apiErr.Message,
			Details: details,
		},
	})
}

// NoRoute is a gin handler for unknown routes (404).
func NoRoute(c *gin.Context) {
	Write(c, NotFound(fmt.Sprintf("route %s %s not found", c.Request.Method, c.Request.URL.Path)))
}

// NoMethod is a gin handler for known paths requested with an unsupported
// method (405). Requires engine.HandleMethodNotAllowed = true.
func NoMethod(c *gin.Context) {
	Write(c, MethodNotAllowed(fmt.Sprintf("method %s is not allowed for %s", c.Request.Method, c.Request.URL.Path)))
}

// Recovery returns a middleware that recovers from panics and responds with a
// 500 INTERNAL_ERROR JSON envelope. The panic value is logged by gin but never
// sent to the client.
func Recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		Write(c, Internal(nil))
	})
}
