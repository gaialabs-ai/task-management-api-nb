package models

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCreateTaskRequestValidateTitle(t *testing.T) {
	assert.NoError(t, CreateTaskRequest{Title: "ok"}.Validate())
	assert.Error(t, CreateTaskRequest{Title: "   "}.Validate())
	assert.NoError(t, CreateTaskRequest{Title: strings.Repeat("a", TitleMaxLength)}.Validate())
	assert.Error(t, CreateTaskRequest{Title: strings.Repeat("a", TitleMaxLength+1)}.Validate())
}
