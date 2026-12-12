package models

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/apperrors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTaskStatus(t *testing.T) {
	for _, s := range []string{"pending", "in_progress", "completed", "cancelled", "on_hold"} {
		got, err := ParseTaskStatus(s)
		require.NoError(t, err, s)
		assert.Equal(t, TaskStatus(s), got)
		assert.True(t, got.IsValid())
	}
	for _, s := range []string{"", "PENDING", "done", " pending"} {
		_, err := ParseTaskStatus(s)
		require.Error(t, err, s)
		assert.True(t, errors.Is(err, apperrors.ErrValidation))
		var verr *apperrors.ValidationError
		require.True(t, errors.As(err, &verr))
		assert.Equal(t, "status", verr.Fields[0].Field)
	}
}

func TestParseTaskPriority(t *testing.T) {
	for _, s := range []string{"low", "medium", "high", "critical"} {
		got, err := ParseTaskPriority(s)
		require.NoError(t, err, s)
		assert.Equal(t, TaskPriority(s), got)
	}
	for _, s := range []string{"", "urgent", "High"} {
		_, err := ParseTaskPriority(s)
		require.Error(t, err, s)
		assert.True(t, errors.Is(err, apperrors.ErrValidation))
	}
}

func TestParseSortOrder(t *testing.T) {
	for _, s := range []string{"created_at_asc", "created_at_desc", "due_date_asc", "due_date_desc", "priority_asc", "priority_desc"} {
		got, err := ParseSortOrder(s)
		require.NoError(t, err, s)
		assert.Equal(t, SortOrder(s), got)
		assert.True(t, got.IsValid())
	}
	for _, s := range []string{"", "name_asc"} {
		_, err := ParseSortOrder(s)
		require.Error(t, err, s)
		assert.True(t, errors.Is(err, apperrors.ErrValidation))
	}
}

func TestPriorityGetValue(t *testing.T) {
	assert.Equal(t, 1, TaskPriorityLow.GetValue())
	assert.Equal(t, 4, TaskPriorityCritical.GetValue())
	assert.Equal(t, 2, TaskPriority("bogus").GetValue())
}

func TestNewErrorResponse_DetailsAlwaysArray(t *testing.T) {
	b, err := json.Marshal(NewErrorResponse("NOT_FOUND", "nope", nil))
	require.NoError(t, err)
	assert.JSONEq(t, `{"error":{"code":"NOT_FOUND","message":"nope","details":[]}}`, string(b))

	b, err = json.Marshal(NewErrorResponse("VALIDATION_ERROR", "bad", []apperrors.FieldError{{Field: "title", Message: "required"}}))
	require.NoError(t, err)
	assert.JSONEq(t, `{"error":{"code":"VALIDATION_ERROR","message":"bad","details":[{"field":"title","message":"required"}]}}`, string(b))
}
