package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTaskStatusIsValid(t *testing.T) {
	for _, s := range []TaskStatus{TaskStatusPending, TaskStatusInProgress, TaskStatusCompleted, TaskStatusCancelled, TaskStatusOnHold} {
		assert.True(t, s.IsValid(), s)
	}
	for _, s := range []TaskStatus{"", "bogus", "PENDING"} {
		assert.False(t, s.IsValid(), s)
	}
}

func TestTaskPriorityIsValid(t *testing.T) {
	for _, p := range []TaskPriority{TaskPriorityLow, TaskPriorityMedium, TaskPriorityHigh, TaskPriorityCritical} {
		assert.True(t, p.IsValid(), p)
	}
	for _, p := range []TaskPriority{"", "urgent", "HIGH"} {
		assert.False(t, p.IsValid(), p)
	}
}

func TestTaskPriorityGetValue(t *testing.T) {
	tests := []struct {
		p    TaskPriority
		want int
	}{
		{TaskPriorityLow, 1},
		{TaskPriorityMedium, 2},
		{TaskPriorityHigh, 3},
		{TaskPriorityCritical, 4},
		{"unknown", 2},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, tt.p.GetValue(), tt.p)
	}
}

func TestSortOrderIsValid(t *testing.T) {
	for _, o := range []SortOrder{SortOrderCreatedAtAsc, SortOrderCreatedAtDesc, SortOrderDueDateAsc, SortOrderDueDateDesc, SortOrderPriorityAsc, SortOrderPriorityDesc} {
		assert.True(t, o.IsValid(), o)
	}
	for _, o := range []SortOrder{"", "bogus", "created_at"} {
		assert.False(t, o.IsValid(), o)
	}
}
