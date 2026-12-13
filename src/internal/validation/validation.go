// Package validation binds and validates HTTP input and renders every failure
// as the standard VALIDATION_ERROR error envelope with field-level details.
package validation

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
)

// Error codes used in the error envelope.
const (
	CodeValidation      = "VALIDATION_ERROR"
	CodeNotFound        = "NOT_FOUND"
	CodeInternal        = "INTERNAL_ERROR"
	CodePayloadTooLarge = "PAYLOAD_TOO_LARGE"
)

// MaxBodyBytes caps the size of a request body.
const MaxBodyBytes int64 = 1 << 20 // 1 MiB

func init() {
	// Report field names as clients know them (json/form/uri tag) instead of Go names.
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterTagNameFunc(func(f reflect.StructField) string {
			for _, key := range []string{"json", "form", "uri"} {
				name := strings.Split(f.Tag.Get(key), ",")[0]
				if name != "" && name != "-" {
					return name
				}
			}
			return f.Name
		})
	}
}

// RespondError writes the standard error envelope.
func RespondError(c *gin.Context, status int, code, message string, details interface{}) {
	c.AbortWithStatusJSON(status, models.ErrorResponse{
		Error: models.ErrorDetail{Code: code, Message: message, Details: details},
	})
}

// RespondValidationError converts err into a 400 VALIDATION_ERROR envelope. A
// validator.ValidationErrors value yields one detail per failed field; any
// other error is reported as a single message.
func RespondValidationError(c *gin.Context, err error) {
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) {
		RespondError(c, http.StatusBadRequest, CodeValidation, "Validation failed", FieldErrors(verrs))
		return
	}
	RespondError(c, http.StatusBadRequest, CodeValidation, err.Error(), nil)
}

// FieldErrors converts validator errors to API field errors.
func FieldErrors(verrs validator.ValidationErrors) []models.FieldError {
	out := make([]models.FieldError, 0, len(verrs))
	for _, fe := range verrs {
		out = append(out, models.FieldError{
			Field:   fieldPath(fe.Namespace()),
			Rule:    fe.Tag(),
			Param:   fe.Param(),
			Message: message(fe),
		})
	}
	return out
}

// fieldPath drops the leading struct name from a validator namespace.
func fieldPath(ns string) string {
	if i := strings.Index(ns, "."); i >= 0 {
		return ns[i+1:]
	}
	return ns
}

func message(fe validator.FieldError) string {
	f := fieldPath(fe.Namespace())
	switch fe.Tag() {
	case "required":
		return f + " is required"
	case "oneof":
		return fmt.Sprintf("%s must be one of: %s", f, strings.ReplaceAll(fe.Param(), " ", ", "))
	case "uuid":
		return f + " must be a valid UUID"
	case "min":
		if isLength(fe) {
			return fmt.Sprintf("%s must be at least %s characters/items", f, fe.Param())
		}
		return fmt.Sprintf("%s must be at least %s", f, fe.Param())
	case "max":
		if isLength(fe) {
			return fmt.Sprintf("%s must be at most %s characters/items", f, fe.Param())
		}
		return fmt.Sprintf("%s must be at most %s", f, fe.Param())
	default:
		return fmt.Sprintf("%s failed validation rule '%s'", f, fe.Tag())
	}
}

func isLength(fe validator.FieldError) bool {
	switch fe.Kind() {
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map:
		return true
	}
	return false
}

// BindJSON strictly decodes the request body into obj (unknown fields rejected,
// body capped at MaxBodyBytes) and validates it. On failure it writes the error
// response and returns false.
func BindJSON(c *gin.Context, obj interface{}) bool {
	body := http.MaxBytesReader(c.Writer, c.Request.Body, MaxBodyBytes)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(obj); err != nil {
		respondDecodeError(c, err)
		return false
	}
	if _, err := dec.Token(); err != io.EOF {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			respondDecodeError(c, err)
			return false
		}
		RespondError(c, http.StatusBadRequest, CodeValidation, "request body must contain a single JSON object", nil)
		return false
	}
	if err := binding.Validator.ValidateStruct(obj); err != nil {
		RespondValidationError(c, err)
		return false
	}
	return true
}

func respondDecodeError(c *gin.Context, err error) {
	var (
		mbe *http.MaxBytesError
		syn *json.SyntaxError
		typ *json.UnmarshalTypeError
	)
	switch {
	case errors.As(err, &mbe):
		RespondError(c, http.StatusRequestEntityTooLarge, CodePayloadTooLarge,
			fmt.Sprintf("request body exceeds %d bytes", MaxBodyBytes), nil)
	case errors.Is(err, io.EOF):
		RespondError(c, http.StatusBadRequest, CodeValidation, "request body is empty", nil)
	case errors.As(err, &syn), errors.Is(err, io.ErrUnexpectedEOF):
		RespondError(c, http.StatusBadRequest, CodeValidation, "malformed JSON in request body", nil)
	case errors.As(err, &typ):
		field := typ.Field
		RespondError(c, http.StatusBadRequest, CodeValidation, "Validation failed", []models.FieldError{{
			Field:   field,
			Rule:    "type",
			Param:   typ.Type.String(),
			Message: fmt.Sprintf("%s must be of type %s", field, typ.Type),
		}})
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		field := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		RespondError(c, http.StatusBadRequest, CodeValidation, "Validation failed", []models.FieldError{{
			Field:   field,
			Rule:    "unknown_field",
			Message: fmt.Sprintf("unknown field %q", field),
		}})
	default:
		RespondError(c, http.StatusBadRequest, CodeValidation, "invalid request body", nil)
	}
}

// BindQuery binds and validates URL query parameters into obj.
func BindQuery(c *gin.Context, obj interface{}) bool {
	if err := c.ShouldBindQuery(obj); err != nil {
		RespondValidationError(c, err)
		return false
	}
	return true
}

// BindURI binds and validates path parameters into obj.
func BindURI(c *gin.Context, obj interface{}) bool {
	if err := c.ShouldBindUri(obj); err != nil {
		RespondValidationError(c, err)
		return false
	}
	return true
}
