package server

import (
	"errors"
	"net/http"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apperr"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/validation"
	"github.com/gin-gonic/gin"
)

const (
	codeValidation = "VALIDATION_ERROR"
	codeNotFound   = "NOT_FOUND"
	codeInternal   = "INTERNAL_ERROR"
)

// respondError maps err onto the {error:{code,message}} envelope. Domain
// errors keep their own safe message; anything else is reported generically
// so internal detail never leaks.
func respondError(c *gin.Context, err error) {
	var domain *apperr.Error
	errors.As(err, &domain)

	switch {
	case errors.Is(err, apperr.ErrNotFound) && domain != nil:
		writeError(c, http.StatusNotFound, codeNotFound, domain.Msg, nil)
	case errors.Is(err, apperr.ErrValidation) && domain != nil:
		var details interface{}
		if len(domain.Fields) > 0 {
			details = domain.Fields
		}
		writeError(c, http.StatusBadRequest, codeValidation, domain.Msg, details)
	default:
		writeError(c, http.StatusInternalServerError, codeInternal, "internal server error", nil)
	}
}

// respondBindError reports a request binding failure as a validation error.
func respondBindError(c *gin.Context, err error) {
	respondError(c, validation.Translate(err))
}

func writeError(c *gin.Context, status int, code, message string, details interface{}) {
	c.AbortWithStatusJSON(status, models.ErrorResponse{
		Error: models.ErrorDetail{Code: code, Message: message, Details: details},
	})
}

// NoRoute answers unknown paths with the standard error envelope.
func NoRoute(c *gin.Context) {
	writeError(c, http.StatusNotFound, codeNotFound, "route not found", nil)
}

// NoMethod answers known paths with an unsupported method.
func NoMethod(c *gin.Context) {
	writeError(c, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed", nil)
}
