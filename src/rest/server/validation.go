package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

func init() {
	// Report validation errors using json/form names rather than Go field names.
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterTagNameFunc(func(f reflect.StructField) string {
			for _, key := range []string{"json", "form"} {
				name := strings.SplitN(f.Tag.Get(key), ",", 2)[0]
				if name == "-" {
					return ""
				}
				if name != "" {
					return name
				}
			}
			return f.Name
		})
	}
}

// respondValidationError writes a 400 VALIDATION_ERROR response with
// field-level details. bodyField names the field reported for errors that
// cannot be attributed to a specific field (e.g. "body" or "query").
func respondValidationError(c *gin.Context, err error, bodyField ...string) {
	fallback := "body"
	if len(bodyField) > 0 {
		fallback = bodyField[0]
	}
	details := toFieldErrors(err, fallback)
	c.JSON(http.StatusBadRequest, models.ErrorResponse{
		Error: models.ErrorDetail{
			Code:    "VALIDATION_ERROR",
			Message: "Request validation failed",
			Details: details,
		},
	})
}

func toFieldErrors(err error, fallback string) []models.FieldError {
	var (
		fieldErrs models.ValidationErrors
		fe        models.FieldError
		verrs     validator.ValidationErrors
		syntaxErr *json.SyntaxError
		typeErr   *json.UnmarshalTypeError
	)
	switch {
	case errors.As(err, &fieldErrs):
		return []models.FieldError(fieldErrs)
	case errors.As(err, &fe):
		return []models.FieldError{fe}
	case errors.As(err, &verrs):
		out := make([]models.FieldError, 0, len(verrs))
		for _, e := range verrs {
			out = append(out, models.FieldError{Field: fieldPath(e), Message: validatorMessage(e)})
		}
		return out
	case errors.Is(err, io.EOF):
		return []models.FieldError{{Field: fallback, Message: "request body is required"}}
	case errors.Is(err, io.ErrUnexpectedEOF), errors.As(err, &syntaxErr):
		return []models.FieldError{{Field: fallback, Message: "malformed JSON"}}
	case errors.As(err, &typeErr):
		field := typeErr.Field
		if field == "" {
			field = fallback
		}
		return []models.FieldError{{Field: field, Message: fmt.Sprintf("invalid type: expected %s", typeErr.Type.String())}}
	default:
		return []models.FieldError{{Field: fallback, Message: "invalid " + fallback}}
	}
}

// fieldPath strips the leading struct name from the namespace.
func fieldPath(e validator.FieldError) string {
	ns := e.Namespace()
	if i := strings.Index(ns, "."); i >= 0 {
		return ns[i+1:]
	}
	return e.Field()
}

func validatorMessage(e validator.FieldError) string {
	isString := e.Kind() == reflect.String
	switch e.Tag() {
	case "required":
		return e.Field() + " is required"
	case "min":
		if isString {
			return fmt.Sprintf("%s must be at least %s characters", e.Field(), e.Param())
		}
		return fmt.Sprintf("%s must be at least %s", e.Field(), e.Param())
	case "max":
		if isString {
			return fmt.Sprintf("%s must be at most %s characters", e.Field(), e.Param())
		}
		return fmt.Sprintf("%s must be at most %s", e.Field(), e.Param())
	default:
		return fmt.Sprintf("%s failed validation: %s", e.Field(), e.Tag())
	}
}

// validateUUIDParam validates a path parameter as a UUID; on failure it writes
// a 400 response and returns false.
func validateUUIDParam(c *gin.Context, param, field string) (string, bool) {
	value := c.Param(param)
	if _, err := uuid.Parse(value); err != nil {
		respondValidationError(c, models.FieldError{Field: field, Message: field + " must be a valid UUID"})
		return "", false
	}
	return value, true
}
