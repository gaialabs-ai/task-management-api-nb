package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/models"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/validation"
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

// bindError converts a Gin binding error (malformed JSON, wrong types,
// unparsable query values, or validator failures) into an
// apperrors.ValidationError with readable field messages.
func bindError(err error) error {
	var verr *apperrors.ValidationError
	if errors.As(err, &verr) {
		return verr
	}
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) {
		return validation.Translate(err)
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return apperrors.NewFieldValidationError(typeErr.Field, "must be of type "+typeErr.Type.String())
	}
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return apperrors.NewFieldValidationError("", "request body must be valid JSON")
	}
	var numErr *strconv.NumError
	if errors.As(err, &numErr) {
		return apperrors.NewFieldValidationError("", "invalid query parameter: "+strconv.Quote(numErr.Num)+" is not a valid number")
	}
	return apperrors.NewFieldValidationError("", "invalid request: "+err.Error())
}
