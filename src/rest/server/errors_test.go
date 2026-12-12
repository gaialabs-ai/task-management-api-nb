package server

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/stretchr/testify/assert"
)

func TestMapError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantFields int
	}{
		{"not found", apperrors.NotFound("task", "1"), http.StatusNotFound, "NOT_FOUND", 0},
		{"wrapped not found", fmt.Errorf("x: %w", apperrors.ErrNotFound), http.StatusNotFound, "NOT_FOUND", 0},
		{"validation", apperrors.NewFieldValidationError("f", "m"), http.StatusBadRequest, "VALIDATION_ERROR", 1},
		{"bare sentinel", apperrors.ErrValidation, http.StatusBadRequest, "VALIDATION_ERROR", 0},
		{"unknown", errors.New("boom"), http.StatusInternalServerError, "INTERNAL_ERROR", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := mapError(tt.err)
			assert.Equal(t, tt.wantStatus, status)
			assert.Equal(t, tt.wantCode, body.Error.Code)
			assert.NotNil(t, body.Error.Details)
			assert.Len(t, body.Error.Details, tt.wantFields)
		})
	}
}
