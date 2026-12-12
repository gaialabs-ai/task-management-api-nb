package models

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListTasksQueryValidate(t *testing.T) {
	f, err := ListTasksQuery{Status: "pending, on_hold", Priority: "high,low", Tags: "a, b", DueAfter: "2025-01-01", CreatedBefore: "2025-06-01T10:00:00Z"}.Validate()
	require.NoError(t, err)
	assert.Equal(t, []TaskStatus{TaskStatusPending, TaskStatusOnHold}, f.Statuses)
	assert.Equal(t, []TaskPriority{TaskPriorityHigh, TaskPriorityLow}, f.Priorities)
	assert.Equal(t, []string{"a", "b"}, f.Tags)
	require.NotNil(t, f.DueAfter)
	assert.Equal(t, 2025, f.DueAfter.Year())

	for _, q := range []ListTasksQuery{
		{Status: "nope"}, {Priority: "nope"}, {DueBefore: "x"},
		{DueAfter: "2025-02-01", DueBefore: "2025-01-01"},
		{CreatedAfter: "2025-02-01", CreatedBefore: "2025-01-01"},
	} {
		_, err := q.Validate()
		var ve *ValidationError
		assert.True(t, errors.As(err, &ve), "%+v", q)
	}
}

func TestTaskFiltersMatches(t *testing.T) {
	now := time.Now()
	assignee := "bob"
	task := &Task{Status: TaskStatusPending, Priority: TaskPriorityHigh, CreatedBy: "system", AssignedTo: &assignee, Tags: []string{"a"}, CreatedAt: now, DueDate: &now}
	f, _ := ListTasksQuery{}.Validate()
	assert.True(t, f.Matches(task))
	f, _ = ListTasksQuery{Tags: "a,b"}.Validate()
	assert.False(t, f.Matches(task))
	f, _ = ListTasksQuery{DueAfter: "2000-01-01"}.Validate()
	assert.True(t, f.Matches(&Task{DueDate: &now}))
	assert.False(t, f.Matches(&Task{}), "tasks without due date never match a due range")
}

func TestDateOnlyBeforeFiltersAreInclusiveOfNamedDay(t *testing.T) {
	f, err := ListTasksQuery{DueBefore: "2024-01-05", CreatedBefore: "2024-01-05"}.Validate()
	require.NoError(t, err)

	sameDay := time.Date(2024, 1, 5, 15, 0, 0, 0, time.UTC)
	nextDay := time.Date(2024, 1, 6, 0, 0, 1, 0, time.UTC)
	assert.True(t, f.Matches(&Task{DueDate: &sameDay, CreatedAt: sameDay}))
	assert.False(t, f.Matches(&Task{DueDate: &nextDay, CreatedAt: sameDay}))
	assert.False(t, f.Matches(&Task{DueDate: &sameDay, CreatedAt: nextDay}))
}

func TestTagsFilterKeepsBlankEntries(t *testing.T) {
	for _, tags := range []string{"go,", " "} {
		f, err := ListTasksQuery{Tags: tags}.Validate()
		require.NoError(t, err)
		assert.False(t, f.Matches(&Task{Tags: []string{"go"}}), "tags=%q", tags)
	}
	f, err := ListTasksQuery{}.Validate()
	require.NoError(t, err)
	assert.True(t, f.Matches(&Task{Tags: []string{"go"}}))
}

func TestTaskFiltersMatchesCombinations(t *testing.T) {
	base := time.Date(2025, 3, 10, 12, 0, 0, 0, time.UTC)
	due := base.Add(48 * time.Hour)
	who := "alice"
	task := &Task{
		Status: TaskStatusPending, Priority: TaskPriorityHigh, AssignedTo: &who,
		CreatedBy: "bob", Tags: []string{"go", "api"}, DueDate: &due, CreatedAt: base,
	}
	other := "carol"

	cases := []struct {
		name  string
		q     ListTasksQuery
		task  *Task
		match bool
	}{
		{"empty", ListTasksQuery{}, task, true},
		{"status hit", ListTasksQuery{Status: "pending,on_hold"}, task, true},
		{"status miss", ListTasksQuery{Status: "completed,on_hold"}, task, false},
		{"priority hit", ListTasksQuery{Priority: "low,high"}, task, true},
		{"priority miss", ListTasksQuery{Priority: "low,critical"}, task, false},
		{"assigned hit", ListTasksQuery{AssignedTo: "alice"}, task, true},
		{"assigned miss", ListTasksQuery{AssignedTo: "carol"}, task, false},
		{"assigned nil", ListTasksQuery{AssignedTo: "alice"}, &Task{}, false},
		{"assigned other", ListTasksQuery{AssignedTo: "alice"}, &Task{AssignedTo: &other}, false},
		{"created_by hit", ListTasksQuery{CreatedBy: "bob"}, task, true},
		{"created_by miss", ListTasksQuery{CreatedBy: "zed"}, task, false},
		{"tags all", ListTasksQuery{Tags: "go,api"}, task, true},
		{"tags missing", ListTasksQuery{Tags: "go,rust"}, task, false},
		{"due_after hit", ListTasksQuery{DueAfter: "2025-03-01"}, task, true},
		{"due_after miss", ListTasksQuery{DueAfter: "2025-04-01"}, task, false},
		{"due_before hit", ListTasksQuery{DueBefore: "2025-04-01"}, task, true},
		{"due_before miss", ListTasksQuery{DueBefore: "2025-03-01"}, task, false},
		{"due filter no due date", ListTasksQuery{DueAfter: "2025-03-01"}, &Task{CreatedAt: base}, false},
		{"created_after hit", ListTasksQuery{CreatedAfter: "2025-03-01"}, task, true},
		{"created_after miss", ListTasksQuery{CreatedAfter: "2025-04-01"}, task, false},
		{"created_before hit", ListTasksQuery{CreatedBefore: "2025-04-01"}, task, true},
		{"created_before miss", ListTasksQuery{CreatedBefore: "2025-03-01"}, task, false},
		{"all match", ListTasksQuery{Status: "pending", Priority: "high", AssignedTo: "alice", CreatedBy: "bob", Tags: "go", DueAfter: "2025-03-01", CreatedBefore: "2025-04-01"}, task, true},
		{"all but one", ListTasksQuery{Status: "pending", Priority: "high", AssignedTo: "alice", CreatedBy: "nobody", Tags: "go"}, task, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := tc.q.Validate()
			require.NoError(t, err)
			assert.Equal(t, tc.match, f.Matches(tc.task))
		})
	}
}
