package server

import (
	"errors"
	"net/http"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// Error codes emitted in the uniform error envelope.
const (
	codeValidation = "VALIDATION_ERROR"
	codeNotFound   = "NOT_FOUND"
	codeInternal   = "INTERNAL_ERROR"
)

// mapError is the single place where service/binding errors are translated to
// an HTTP status and error envelope, using errors.Is / errors.As.
func mapError(err error) (int, models.ErrorResponse) {
	var verr *apperrors.ValidationError
	switch {
	case errors.As(err, &verr):
		return http.StatusBadRequest, models.NewErrorResponse(codeValidation, verr.Error(), verr.Fields)
	case errors.Is(err, apperrors.ErrValidation):
		return http.StatusBadRequest, models.NewErrorResponse(codeValidation, err.Error(), nil)
	case errors.Is(err, apperrors.ErrNotFound):
		return http.StatusNotFound, models.NewErrorResponse(codeNotFound, err.Error(), nil)
	default:
		return http.StatusInternalServerError, models.NewErrorResponse(codeInternal, err.Error(), nil)
	}
}

// writeError maps err and writes the JSON error response.
func writeError(c *gin.Context, err error) {
	status, body := mapError(err)
	c.JSON(status, body)
}

// bindError converts a Gin binding error into an apperrors.ValidationError.
func bindError(err error) error {
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) {
		fields := make([]apperrors.FieldError, 0, len(verrs))
		for _, fe := range verrs {
			fields = append(fields, apperrors.FieldError{
				Field:   fe.Field(),
				Message: "failed validation '" + fe.Tag() + "'",
			})
		}
		return apperrors.NewValidationError(fields...)
	}
	return apperrors.NewFieldValidationError("", err.Error())
}
