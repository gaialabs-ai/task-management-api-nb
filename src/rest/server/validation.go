package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

// maxBodyBytes caps the size of JSON request bodies.
const maxBodyBytes = 1 << 20 // 1 MiB

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	setupOnce   sync.Once
)

// setupValidator configures the validator engine used by gin binding: JSON/form
// tag names in error output and the custom model validators.
func setupValidator() {
	setupOnce.Do(func() {
		v, ok := binding.Validator.Engine().(*validator.Validate)
		if !ok {
			panic("unexpected validator engine")
		}
		v.RegisterTagNameFunc(func(f reflect.StructField) string {
			for _, key := range []string{"json", "form"} {
				name := strings.Split(f.Tag.Get(key), ",")[0]
				if name != "" && name != "-" {
					return name
				}
			}
			return f.Name
		})
		if err := models.RegisterValidators(v); err != nil {
			panic(err)
		}
	})
}

// translateValidationErrors converts validator errors into field/message pairs
// that use the JSON (or form) names of the offending fields.
func translateValidationErrors(errs validator.ValidationErrors) []models.ValidationDetail {
	details := make([]models.ValidationDetail, 0, len(errs))
	for _, fe := range errs {
		details = append(details, models.ValidationDetail{
			Field:   fieldPath(fe),
			Message: validationMessage(fe),
		})
	}
	return details
}

// fieldPath strips the root struct name from the namespace (e.g. "tags[0]").
func fieldPath(fe validator.FieldError) string {
	ns := fe.Namespace()
	if i := strings.Index(ns, "."); i >= 0 {
		return ns[i+1:]
	}
	return fe.Field()
}

func validationMessage(fe validator.FieldError) string {
	unit := "characters"
	switch fe.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		unit = "items"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		unit = ""
	}
	bound := func(kind string) string {
		if unit == "" {
			return fmt.Sprintf("must be %s %s", kind, fe.Param())
		}
		return fmt.Sprintf("must be %s %s %s", kind, fe.Param(), unit)
	}
	switch fe.Tag() {
	case "required":
		return "is required"
	case "notblank":
		return "must not be blank"
	case "min":
		return bound("at least")
	case "max":
		return bound("at most")
	case "oneof":
		return "must be one of: " + strings.Join(strings.Fields(fe.Param()), ", ")
	case "pagetoken":
		return "must be a non-negative integer"
	case "tagslist":
		return fmt.Sprintf("must be a comma-separated list of at most %d non-blank tags of at most %d characters",
			models.MaxTags, models.MaxTagLength)
	case "validdate":
		return "must be a valid date"
	default:
		return "is invalid"
	}
}

// validateStruct validates obj and returns translated details (nil when valid).
func validateStruct(obj any) []models.ValidationDetail {
	err := binding.Validator.ValidateStruct(obj)
	if err == nil {
		return nil
	}
	var ves validator.ValidationErrors
	if errors.As(err, &ves) {
		return translateValidationErrors(ves)
	}
	return []models.ValidationDetail{{Field: "body", Message: "is invalid"}}
}

// writeValidationError writes a VALIDATION_ERROR response with details.
func writeValidationError(c *gin.Context, status int, details ...models.ValidationDetail) {
	c.JSON(status, models.ErrorResponse{
		Error: models.ErrorDetail{
			Code:    "VALIDATION_ERROR",
			Message: "Request validation failed",
			Details: details,
		},
	})
}

// bindBody decodes a JSON request body into obj with a size limit and unknown
// field rejection, then validates it. It writes the error response and returns
// false on failure.
func bindBody(c *gin.Context, obj any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()

	err := dec.Decode(obj)
	if err == nil {
		_, err = dec.Token()
		switch {
		case errors.Is(err, io.EOF):
			err = nil
		case !isMaxBytes(err):
			writeValidationError(c, http.StatusBadRequest,
				models.ValidationDetail{Field: "body", Message: "must contain a single JSON object"})
			return false
		}
	}
	if err != nil {
		status, detail := translateDecodeError(err)
		writeValidationError(c, status, detail)
		return false
	}

	if n, ok := obj.(interface{ Normalize() }); ok {
		n.Normalize()
	}
	if details := validateStruct(obj); len(details) > 0 {
		writeValidationError(c, http.StatusBadRequest, details...)
		return false
	}
	return true
}

func isMaxBytes(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe)
}

// translateDecodeError maps JSON decoding failures to a status and detail.
func translateDecodeError(err error) (int, models.ValidationDetail) {
	var (
		syntaxErr *json.SyntaxError
		typeErr   *json.UnmarshalTypeError
		maxErr    *http.MaxBytesError
	)
	switch {
	case errors.As(err, &maxErr):
		return http.StatusRequestEntityTooLarge, models.ValidationDetail{
			Field: "body", Message: fmt.Sprintf("must not exceed %d bytes", maxBodyBytes)}
	case errors.Is(err, io.EOF):
		return http.StatusBadRequest, models.ValidationDetail{Field: "body", Message: "is required"}
	case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
		return http.StatusBadRequest, models.ValidationDetail{Field: "body", Message: "must be valid JSON"}
	case errors.As(err, &typeErr):
		field := typeErr.Field
		if field == "" {
			field = "body"
		}
		return http.StatusBadRequest, models.ValidationDetail{
			Field: field, Message: "must be of type " + jsonTypeName(typeErr.Type)}
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		name := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return http.StatusBadRequest, models.ValidationDetail{Field: name, Message: "is not a recognized field"}
	default:
		return http.StatusBadRequest, models.ValidationDetail{Field: "body", Message: "contains an invalid value"}
	}
}

func jsonTypeName(t reflect.Type) string {
	if t == nil {
		return "a different type"
	}
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Struct:
		if t.String() == "time.Time" {
			return "RFC 3339 timestamp"
		}
		return "object"
	default:
		return t.Kind().String()
	}
}

// bindQuery binds and validates query parameters. page_size is checked up front
// so that non-numeric values yield a field-specific message.
func bindQuery(c *gin.Context, obj any) bool {
	if raw, ok := c.GetQuery("page_size"); ok {
		if _, err := strconv.Atoi(raw); err != nil {
			writeValidationError(c, http.StatusBadRequest,
				models.ValidationDetail{Field: "page_size", Message: "must be an integer"})
			return false
		}
	}
	if err := c.ShouldBindQuery(obj); err != nil {
		var ves validator.ValidationErrors
		if errors.As(err, &ves) {
			writeValidationError(c, http.StatusBadRequest, translateValidationErrors(ves)...)
		} else {
			writeValidationError(c, http.StatusBadRequest,
				models.ValidationDetail{Field: "query", Message: "contains an invalid value"})
		}
		return false
	}
	return true
}

// validUUIDParam checks that a path parameter is a canonical UUID. It writes a
// 400 VALIDATION_ERROR and returns false otherwise.
func validUUIDParam(c *gin.Context, name string) bool {
	if uuidPattern.MatchString(c.Param(name)) {
		return true
	}
	writeValidationError(c, http.StatusBadRequest,
		models.ValidationDetail{Field: name, Message: "must be a valid UUID"})
	return false
}
