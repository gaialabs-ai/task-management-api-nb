// Package validation wraps validator v10 with the project's custom rules and
// translates validator failures into apperrors.ValidationError values whose
// field names are the JSON (or query) names and whose messages are readable.
package validation

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/go-playground/validator/v10"
)

// Rule limits shared by the struct tags and the custom validators.
const (
	TitleMinLength = 1
	TitleMaxLength = 200
	TagMaxLength   = 30
)

// Enum lists used inside `oneof` tags (kept here for documentation; struct
// tags must be string literals).
const (
	// StatusValues documents the accepted task status values.
	StatusValues = "pending in_progress completed cancelled on_hold"
	// PriorityValues documents the accepted task priority values.
	PriorityValues = "low medium high critical"
	// SortOrderValues documents the accepted sort order values.
	SortOrderValues = "created_at_asc created_at_desc due_date_asc due_date_desc priority_asc priority_desc"
)

var tagFormat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

var (
	once     sync.Once
	instance *validator.Validate
)

// get lazily builds the shared validator instance.
func get() *validator.Validate {
	once.Do(func() {
		v := validator.New(validator.WithRequiredStructEnabled())
		v.RegisterTagNameFunc(jsonName)
		must(v.RegisterValidation("title", validTitle))
		must(v.RegisterValidation("notblank", notBlank))
		must(v.RegisterValidation("duedate", validDueDate))
		must(v.RegisterValidation("tagformat", validTagFormat))
		must(v.RegisterValidation("taglist", validTagList))
		must(v.RegisterValidation("pagetoken", validPageToken))
		instance = v
	})
	return instance
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// jsonName makes validator report the JSON (or query "form") name of a field.
func jsonName(f reflect.StructField) string {
	for _, key := range []string{"json", "form"} {
		name := strings.Split(f.Tag.Get(key), ",")[0]
		if name == "-" {
			return ""
		}
		if name != "" {
			return name
		}
	}
	return f.Name
}

func validTitle(fl validator.FieldLevel) bool {
	s := strings.TrimSpace(fl.Field().String())
	n := utf8.RuneCountInString(s)
	return n >= TitleMinLength && n <= TitleMaxLength
}

func notBlank(fl validator.FieldLevel) bool {
	return strings.TrimSpace(fl.Field().String()) != ""
}

// validDueDate rejects due dates that are in the past.
func validDueDate(fl validator.FieldLevel) bool {
	t, ok := fl.Field().Interface().(time.Time)
	if !ok {
		return false
	}
	return !t.Before(time.Now())
}

func validTagFormat(fl validator.FieldLevel) bool {
	s := fl.Field().String()
	return len(s) <= TagMaxLength && tagFormat.MatchString(s)
}

// validTagList checks a comma separated tags filter has no blank entries.
func validTagList(fl validator.FieldLevel) bool {
	for _, part := range strings.Split(fl.Field().String(), ",") {
		if strings.TrimSpace(part) == "" {
			return false
		}
	}
	return true
}

func validPageToken(fl validator.FieldLevel) bool {
	n, err := strconv.Atoi(fl.Field().String())
	return err == nil && n >= 0
}

// Struct validates s using its `validate` tags. It returns nil or an
// *apperrors.ValidationError.
func Struct(s any) error {
	return Translate(get().Struct(s))
}

// Var validates a single value against a validator tag expression, reporting
// failures against the given field name.
func Var(field string, value any, tag string) error {
	return translate(get().Var(value, tag), func(validator.FieldError) string { return field })
}

// UUID validates that value is a well-formed UUID (used for :id/:commentId).
func UUID(field, value string) error {
	return Var(field, value, "required,uuid")
}

// Translate converts validator errors into an *apperrors.ValidationError.
// Errors of other types are returned unchanged; nil stays nil.
func Translate(err error) error {
	return translate(err, fieldName)
}

// translate maps validator failures to field errors, naming each field with name.
func translate(err error, name func(validator.FieldError) string) error {
	if err == nil {
		return nil
	}
	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) {
		return err
	}
	fields := make([]apperrors.FieldError, 0, len(verrs))
	for _, fe := range verrs {
		fields = append(fields, apperrors.FieldError{Field: name(fe), Message: message(fe)})
	}
	return apperrors.NewValidationError(fields...)
}

// fieldName strips the leading struct type from the namespace, leaving the
// JSON path, e.g. "tags[0]".
func fieldName(fe validator.FieldError) string {
	ns := fe.Namespace()
	if i := strings.Index(ns, "."); i >= 0 {
		return ns[i+1:]
	}
	return ns
}

// message maps a failed tag to a human readable message.
func message(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "min":
		return "must be at least " + sizeText(fe)
	case "max":
		return "must be at most " + sizeText(fe)
	case "oneof":
		return "must be one of: " + strings.Join(strings.Fields(fe.Param()), ", ")
	case "uuid":
		return "must be a valid UUID"
	case "title":
		return fmt.Sprintf("must be between %d and %d characters after trimming whitespace", TitleMinLength, TitleMaxLength)
	case "notblank":
		return "must not be blank"
	case "duedate":
		return "must not be in the past"
	case "tagformat":
		return fmt.Sprintf("must be at most %d characters, start with a letter or digit and contain only letters, digits, '_', '-' or '.'", TagMaxLength)
	case "taglist":
		return "must be a comma-separated list of non-blank tags"
	case "pagetoken":
		return "must be a non-negative integer"
	default:
		return "failed validation '" + fe.Tag() + "'"
	}
}

func sizeText(fe validator.FieldError) string {
	switch fe.Kind() {
	case reflect.String:
		if fe.Param() == "1" {
			return "1 character"
		}
		return fe.Param() + " characters"
	case reflect.Slice, reflect.Array, reflect.Map:
		return fe.Param() + " items"
	default:
		return fe.Param()
	}
}
