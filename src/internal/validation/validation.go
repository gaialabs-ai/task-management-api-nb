// Package validation wires validator/v10 into Gin's binding: it registers the
// custom validators used by the request models and translates validation and
// decoding failures into apperr errors with field-level details.
package validation

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apperr"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

const (
	maxTagLength = 50
	maxTagCount  = 20
)

var (
	once  sync.Once
	idVal = validator.New()
)

// Register installs the custom validators and the JSON/form field-name
// resolver on Gin's default validator. It is safe to call more than once.
func Register() {
	once.Do(func() {
		if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
			setup(v)
		}
	})
}

func setup(v *validator.Validate) {
	v.RegisterTagNameFunc(fieldName)
	must(v.RegisterValidation("task_status", func(fl validator.FieldLevel) bool {
		return models.TaskStatus(fl.Field().String()).IsValid()
	}))
	must(v.RegisterValidation("task_priority", func(fl validator.FieldLevel) bool {
		return models.TaskPriority(fl.Field().String()).IsValid()
	}))
	must(v.RegisterValidation("sort_order", func(fl validator.FieldLevel) bool {
		return models.SortOrder(fl.Field().String()).IsValid()
	}))
	must(v.RegisterValidation("tag", func(fl validator.FieldLevel) bool {
		return ValidTag(fl.Field().String())
	}))
	must(v.RegisterValidation("tag_list", func(fl validator.FieldLevel) bool {
		return ValidTagList(fl.Field().String())
	}))
	must(v.RegisterValidation("page_token", func(fl validator.FieldLevel) bool {
		n, err := strconv.Atoi(fl.Field().String())
		return err == nil && n >= 0
	}))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// fieldName reports the JSON or form name of a struct field.
func fieldName(f reflect.StructField) string {
	for _, key := range []string{"json", "form"} {
		name := strings.Split(f.Tag.Get(key), ",")[0]
		if name == "-" {
			continue
		}
		if name != "" {
			return name
		}
	}
	return f.Name
}

// ValidTag reports whether s is an acceptable tag: non-blank after trimming,
// at most 50 characters and free of commas (the list filter splits on them).
func ValidTag(s string) bool {
	trimmed := strings.TrimSpace(s)
	return trimmed != "" && len(trimmed) <= maxTagLength && !strings.Contains(s, ",")
}

// ValidTagList validates a comma-separated tag filter.
func ValidTagList(s string) bool {
	parts := strings.Split(s, ",")
	if len(parts) > maxTagCount {
		return false
	}
	for _, p := range parts {
		if !ValidTag(p) {
			return false
		}
	}
	return true
}

func init() { setup(idVal) }

// ValidateUUID checks that value is a UUID, naming field in the error.
func ValidateUUID(field, value string) error {
	if err := idVal.Var(value, "uuid"); err != nil {
		return apperr.ValidationFields("validation failed",
			apperr.FieldError{Field: field, Message: "must be a valid UUID"})
	}
	return nil
}

// Translate converts a Gin binding error into an *apperr.Error. Anything
// that is not recognised becomes a generic validation error that does not
// echo decoder internals.
func Translate(err error) error {
	if err == nil {
		return nil
	}
	var ve validator.ValidationErrors
	if errors.As(err, &ve) {
		fields := make([]apperr.FieldError, 0, len(ve))
		for _, fe := range ve {
			fields = append(fields, apperr.FieldError{Field: fieldPath(fe), Message: describe(fe)})
		}
		return apperr.ValidationFields("validation failed", fields...)
	}
	var ute *json.UnmarshalTypeError
	if errors.As(err, &ute) {
		return apperr.ValidationFields("validation failed", apperr.FieldError{
			Field:   ute.Field,
			Message: fmt.Sprintf("must be of type %s", ute.Type.String()),
		})
	}
	var se *json.SyntaxError
	if errors.As(err, &se) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return apperr.Validation("malformed JSON request body")
	}
	var ne *strconv.NumError
	if errors.As(err, &ne) {
		return apperr.ValidationFields("validation failed",
			apperr.FieldError{Field: "", Message: "must be a number"})
	}
	return apperr.Validation("invalid request")
}

// fieldPath strips the leading struct name from the namespace.
func fieldPath(fe validator.FieldError) string {
	ns := fe.Namespace()
	if i := strings.Index(ns, "."); i >= 0 {
		return ns[i+1:]
	}
	return ns
}

func describe(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "min":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("must be at least %s characters", fe.Param())
		}
		return fmt.Sprintf("must be at least %s", fe.Param())
	case "max":
		switch fe.Kind() {
		case reflect.String:
			return fmt.Sprintf("must be at most %s characters", fe.Param())
		case reflect.Slice:
			return fmt.Sprintf("must contain at most %s items", fe.Param())
		}
		return fmt.Sprintf("must be at most %s", fe.Param())
	case "task_status":
		return "must be one of: pending, in_progress, completed, cancelled, on_hold"
	case "task_priority":
		return "must be one of: low, medium, high, critical"
	case "sort_order":
		return "must be one of: created_at_asc, created_at_desc, due_date_asc, due_date_desc, priority_asc, priority_desc"
	case "tag":
		return fmt.Sprintf("must be a non-blank tag of at most %d characters without commas", maxTagLength)
	case "tag_list":
		return fmt.Sprintf("must be at most %d comma-separated non-blank tags of at most %d characters", maxTagCount, maxTagLength)
	case "page_token":
		return "must be a non-negative integer"
	default:
		return fmt.Sprintf("failed validation %q", fe.Tag())
	}
}
