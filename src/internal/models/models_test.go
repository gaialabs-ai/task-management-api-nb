package models

import (
	"encoding/json"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaskStatus_IsValid(t *testing.T) {
	tests := []struct {
		in   TaskStatus
		want bool
	}{
		{TaskStatusPending, true}, {TaskStatusInProgress, true}, {TaskStatusCompleted, true},
		{TaskStatusCancelled, true}, {TaskStatusOnHold, true},
		{"", false}, {"PENDING", false}, {"done", false}, {" pending", false},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, tc.in.IsValid(), "status %q", tc.in)
	}
}

func TestTaskPriority_IsValid(t *testing.T) {
	tests := []struct {
		in   TaskPriority
		want bool
	}{
		{TaskPriorityLow, true}, {TaskPriorityMedium, true}, {TaskPriorityHigh, true}, {TaskPriorityCritical, true},
		{"", false}, {"urgent", false}, {"HIGH", false},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, tc.in.IsValid(), "priority %q", tc.in)
	}
}

func TestTaskPriority_GetValue(t *testing.T) {
	tests := []struct {
		in   TaskPriority
		want int
	}{
		{TaskPriorityLow, 1}, {TaskPriorityMedium, 2}, {TaskPriorityHigh, 3}, {TaskPriorityCritical, 4},
		{"", 2}, {"unknown", 2},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, tc.in.GetValue(), "priority %q", tc.in)
	}
}

func TestSortOrder_IsValid(t *testing.T) {
	for _, o := range []SortOrder{SortOrderCreatedAtAsc, SortOrderCreatedAtDesc, SortOrderDueDateAsc,
		SortOrderDueDateDesc, SortOrderPriorityAsc, SortOrderPriorityDesc} {
		assert.True(t, o.IsValid(), string(o))
	}
	for _, o := range []SortOrder{"", "name_asc", "CREATED_AT_ASC"} {
		assert.False(t, o.IsValid(), string(o))
	}
}

func TestCreateCommentRequest_Normalize(t *testing.T) {
	r := CreateCommentRequest{Author: "  a b \n", Body: "\t body  "}
	r.Normalize()
	assert.Equal(t, "a b", r.Author)
	assert.Equal(t, "body", r.Body)
}

func TestJSONShape(t *testing.T) {
	b, err := json.Marshal(ErrorResponse{Error: ErrorDetail{Code: "C", Message: "m",
		Details: []ValidationDetail{{Field: "f", Message: "x"}}}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"error":{"code":"C","message":"m","details":[{"field":"f","message":"x"}]}}`, string(b))

	b, err = json.Marshal(ErrorResponse{Error: ErrorDetail{Code: "C", Message: "m"}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"error":{"code":"C","message":"m"}}`, string(b))
}

type tagHolder struct {
	S string `validate:"notblank"`
	P string `validate:"pagetoken"`
	T string `validate:"tagslist"`
	D struct {
		V interface{} `validate:"-"`
	}
}

func TestCustomValidators(t *testing.T) {
	v := validator.New()
	require.NoError(t, RegisterValidators(v))

	type blank struct {
		S string `validate:"notblank"`
	}
	for s, ok := range map[string]bool{"a": true, " a ": true, "": false, "   ": false, "\t\n": false} {
		assert.Equal(t, ok, v.Struct(blank{S: s}) == nil, "notblank %q", s)
	}
	type tok struct {
		P string `validate:"pagetoken"`
	}
	for s, ok := range map[string]bool{"0": true, "25": true, "-1": false, "x": false, "1.5": false, "": false} {
		assert.Equal(t, ok, v.Struct(tok{P: s}) == nil, "pagetoken %q", s)
	}
	type tl struct {
		T string `validate:"tagslist"`
	}
	long := make([]byte, MaxTagLength+1)
	for i := range long {
		long[i] = 'a'
	}
	huge := make([]byte, MaxQueryTagsLen+1)
	for i := range huge {
		huge[i] = 'a'
	}
	for s, ok := range map[string]bool{"a": true, "a, b": true, "a,,b": false, " ": false, string(long): false,
		string(long[:MaxTagLength]): true, string(huge): false} {
		assert.Equal(t, ok, v.Struct(tl{T: s}) == nil, "tagslist len %d", len(s))
	}
	// non-string type for notblank passes through
	type num struct {
		N int `validate:"notblank"`
	}
	assert.NoError(t, v.Struct(num{N: 0}))
}
