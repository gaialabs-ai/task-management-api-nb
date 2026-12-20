package apperr

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKinds(t *testing.T) {
	nf := NotFound("task %s not found", "1")
	assert.Equal(t, "task 1 not found", nf.Error())
	assert.True(t, errors.Is(nf, ErrNotFound))
	assert.False(t, errors.Is(nf, ErrValidation))

	v := Validation("bad %s", "x")
	assert.True(t, errors.Is(v, ErrValidation))
	assert.False(t, errors.Is(v, ErrNotFound))
}

func TestWrappedAndFields(t *testing.T) {
	err := fmt.Errorf("ctx: %w", ValidationFields("failed", FieldError{Field: "a", Message: "m"}))
	assert.True(t, errors.Is(err, ErrValidation))
	var e *Error
	assert.True(t, errors.As(err, &e))
	assert.Len(t, e.Fields, 1)
}
