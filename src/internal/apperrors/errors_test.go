package apperrors

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidationError_IsAndUnwrap(t *testing.T) {
	err := NewFieldValidationError("title", "required")
	assert.True(t, errors.Is(err, ErrValidation))
	assert.False(t, errors.Is(err, ErrNotFound))
	assert.Equal(t, ErrValidation, err.Unwrap())
}

func TestValidationError_AsThroughWrapping(t *testing.T) {
	wrapped := fmt.Errorf("ctx: %w", NewValidationError(
		FieldError{Field: "a", Message: "bad"},
		FieldError{Field: "b", Message: "worse"},
	))
	var verr *ValidationError
	require.True(t, errors.As(wrapped, &verr))
	assert.Len(t, verr.Fields, 2)
	assert.True(t, errors.Is(wrapped, ErrValidation))
}

func TestValidationError_Error(t *testing.T) {
	tests := []struct {
		name string
		err  *ValidationError
		want string
	}{
		{"empty", NewValidationError(), "validation failed"},
		{"nil", nil, "validation failed"},
		{"one field", NewFieldValidationError("title", "required"), "validation failed: title: required"},
		{"no field name", NewFieldValidationError("", "boom"), "validation failed: boom"},
		{"multiple", NewValidationError(FieldError{"a", "x"}, FieldError{"b", "y"}), "validation failed: a: x; b: y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.err.Error())
		})
	}
}

func TestNotFound(t *testing.T) {
	err := NotFound("task", "abc")
	assert.True(t, errors.Is(err, ErrNotFound))
	assert.False(t, errors.Is(err, ErrValidation))
	assert.Equal(t, "task with ID abc not found", err.Error())
}

func TestNotFoundOn(t *testing.T) {
	err := NotFoundOn("comment", "c1", "task", "t1")
	assert.True(t, errors.Is(err, ErrNotFound))
	assert.Equal(t, "comment with ID c1 not found on task t1", err.Error())
}
