package apierror

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

// Names of the custom validation tags usable in `binding:"..."` struct tags.
const (
	TagTaskStatus   = "task_status"
	TagTaskPriority = "task_priority"
	TagSortOrder    = "sort_order"
)

var (
	statusValues = []string{
		string(models.TaskStatusPending),
		string(models.TaskStatusInProgress),
		string(models.TaskStatusCompleted),
		string(models.TaskStatusCancelled),
		string(models.TaskStatusOnHold),
	}
	priorityValues = []string{
		string(models.TaskPriorityLow),
		string(models.TaskPriorityMedium),
		string(models.TaskPriorityHigh),
		string(models.TaskPriorityCritical),
	}
	sortOrderValues = []string{
		string(models.SortOrderCreatedAtAsc),
		string(models.SortOrderCreatedAtDesc),
		string(models.SortOrderDueDateAsc),
		string(models.SortOrderDueDateDesc),
		string(models.SortOrderPriorityAsc),
		string(models.SortOrderPriorityDesc),
		string(models.SortOrderTitleAsc),
		string(models.SortOrderTitleDesc),
		string(models.SortOrderUpdatedAtAsc),
		string(models.SortOrderUpdatedAtDesc),
	}
)

// StatusMessage returns the field message for an invalid task status.
func StatusMessage() string { return "must be one of: " + strings.Join(statusValues, ", ") }

// PriorityMessage returns the field message for an invalid task priority.
func PriorityMessage() string { return "must be one of: " + strings.Join(priorityValues, ", ") }

// enumValidator builds a validator.Func that accepts only strings for which
// valid returns true. Empty values are rejected, so combine with omitempty for
// optional fields.
func enumValidator(valid func(string) bool) validator.Func {
	return func(fl validator.FieldLevel) bool {
		f := fl.Field()
		if f.Kind() != reflect.String {
			return false
		}
		return valid(f.String())
	}
}

// RegisterValidators registers the custom enum validators and a tag-name
// function (json, then form) on v so that field errors use the names clients
// see in requests.
func RegisterValidators(v *validator.Validate) error {
	v.RegisterTagNameFunc(tagName)

	validators := map[string]validator.Func{
		TagTaskStatus:   enumValidator(func(s string) bool { return models.TaskStatus(s).IsValid() }),
		TagTaskPriority: enumValidator(func(s string) bool { return models.TaskPriority(s).IsValid() }),
		TagSortOrder:    enumValidator(func(s string) bool { return models.SortOrder(s).IsValid() }),
	}
	for tag, fn := range validators {
		if err := v.RegisterValidation(tag, fn); err != nil {
			return fmt.Errorf("register validation %q: %w", tag, err)
		}
	}
	return nil
}

var registerOnce sync.Once

// RegisterGinValidators registers the custom validators on gin's binding
// validator. It is safe to call multiple times and must run before the first
// request is bound. It panics if gin's validator is not validator v10.
func RegisterGinValidators() {
	registerOnce.Do(func() {
		v, ok := binding.Validator.Engine().(*validator.Validate)
		if !ok {
			panic("apierror: gin binding validator is not *validator.Validate")
		}
		if err := RegisterValidators(v); err != nil {
			panic("apierror: " + err.Error())
		}
	})
}

// tagName returns the json (preferred) or form tag name of a struct field.
func tagName(fld reflect.StructField) string {
	for _, key := range []string{"json", "form"} {
		name := strings.SplitN(fld.Tag.Get(key), ",", 2)[0]
		if name != "" && name != "-" {
			return name
		}
	}
	return fld.Name
}

// FieldErrors converts validator errors into field-level details.
func FieldErrors(errs validator.ValidationErrors) []FieldError {
	details := make([]FieldError, 0, len(errs))
	for _, fe := range errs {
		details = append(details, FieldError{Field: fe.Field(), Message: fieldMessage(fe)})
	}
	return details
}

func fieldMessage(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "min":
		switch fe.Kind() {
		case reflect.String:
			return fmt.Sprintf("must be at least %s characters long", fe.Param())
		case reflect.Slice, reflect.Array, reflect.Map:
			return fmt.Sprintf("must contain at least %s items", fe.Param())
		default:
			return fmt.Sprintf("must be at least %s", fe.Param())
		}
	case "max":
		switch fe.Kind() {
		case reflect.String:
			return fmt.Sprintf("must be at most %s characters long", fe.Param())
		case reflect.Slice, reflect.Array, reflect.Map:
			return fmt.Sprintf("must contain at most %s items", fe.Param())
		default:
			return fmt.Sprintf("must be at most %s", fe.Param())
		}
	case TagTaskStatus:
		return StatusMessage()
	case TagTaskPriority:
		return PriorityMessage()
	case TagSortOrder:
		return "must be one of: " + strings.Join(sortOrderValues, ", ")
	default:
		return "is invalid"
	}
}

// FromBindError converts an error returned by ShouldBindJSON into an *Error.
// Validation failures become 400 VALIDATION_ERROR with field details; empty,
// malformed or wrongly typed JSON becomes 400 INVALID_JSON.
func FromBindError(err error) *Error {
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) {
		return Validation("request validation failed", FieldErrors(verrs)...)
	}

	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, io.EOF):
		return MalformedJSON("request body must not be empty")
	case errors.Is(err, io.ErrUnexpectedEOF):
		return MalformedJSON("malformed JSON: unexpected end of input")
	case errors.As(err, &syntaxErr):
		return MalformedJSON(fmt.Sprintf("malformed JSON at offset %d", syntaxErr.Offset))
	case errors.As(err, &typeErr):
		msg := fmt.Sprintf("must be of type %s", typeErr.Type.String())
		if typeErr.Field == "" {
			return MalformedJSON("request body has an invalid type: " + msg)
		}
		return MalformedJSON(
			fmt.Sprintf("invalid value for field '%s'", typeErr.Field),
			FieldError{Field: typeErr.Field, Message: msg},
		)
	default:
		return MalformedJSON("request body is not valid JSON")
	}
}

// FromQueryError converts an error returned by ShouldBindQuery into an *Error.
func FromQueryError(err error) *Error {
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) {
		return Validation("query parameter validation failed", FieldErrors(verrs)...)
	}
	return Validation("invalid query parameters")
}
