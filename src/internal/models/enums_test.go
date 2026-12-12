package models

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestEnumIsValid(t *testing.T) {
	assert.True(t, TaskPriorityCritical.IsValid())
	assert.False(t, TaskPriority("urgent").IsValid())
	assert.False(t, TaskPriority("").IsValid())
	assert.False(t, TaskStatus("").IsValid())
	for _, o := range []SortOrder{SortOrderCreatedAtAsc, SortOrderCreatedAtDesc, SortOrderDueDateAsc,
		SortOrderDueDateDesc, SortOrderPriorityAsc, SortOrderPriorityDesc} {
		assert.True(t, o.IsValid(), string(o))
		got, err := ParseSortOrder(string(o))
		assert.NoError(t, err)
		assert.Equal(t, o, got)
	}
	_, err := ParseSortOrder("bogus")
	assert.Error(t, err)
}

func TestPriorityGetValueAll(t *testing.T) {
	cases := map[TaskPriority]int{
		TaskPriorityLow: 1, TaskPriorityMedium: 2, TaskPriorityHigh: 3, TaskPriorityCritical: 4, "unknown": 2,
	}
	for p, want := range cases {
		assert.Equal(t, want, p.GetValue(), string(p))
	}
}

func TestRequestValidateMethods(t *testing.T) {
	long := strings.Repeat("x", 201)
	past := time.Now().Add(-time.Hour)
	bad := "nope"
	st := TaskStatus(bad)

	assert.NoError(t, CreateTaskRequest{Title: "ok"}.Validate())
	assert.Error(t, CreateTaskRequest{Title: long}.Validate())
	assert.Error(t, CreateTaskRequest{Title: "ok", DueDate: &past}.Validate())
	assert.NoError(t, UpdateTaskRequest{}.Validate())
	assert.Error(t, UpdateTaskRequest{Status: &st}.Validate())
	assert.NoError(t, UpdateTaskStatusRequest{Status: TaskStatusCompleted}.Validate())
	assert.Error(t, UpdateTaskStatusRequest{Status: st}.Validate())
	assert.NoError(t, SearchTasksQuery{Query: "a", PageSize: 1}.Validate())
	assert.Error(t, SearchTasksQuery{Query: "  ", PageSize: 1}.Validate())
	assert.NoError(t, ListTasksQuery{PageSize: 100}.Validate())
	assert.Error(t, ListTasksQuery{PageSize: 101}.Validate())
	assert.NoError(t, CreateCommentRequest{Body: "hi", Author: "me"}.Validate())
	assert.Error(t, CreateCommentRequest{}.Validate())
}
