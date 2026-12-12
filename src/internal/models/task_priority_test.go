package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTaskPriorityGetValue(t *testing.T) {
	assert.Equal(t, 1, TaskPriorityLow.GetValue())
	assert.Equal(t, 2, TaskPriorityMedium.GetValue())
	assert.Equal(t, 3, TaskPriorityHigh.GetValue())
	assert.Equal(t, 4, TaskPriorityCritical.GetValue())
	assert.Equal(t, 2, TaskPriority("bogus").GetValue())
}
