package validation

import (
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apperr"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin/binding"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fields(t *testing.T, err error) []apperr.FieldError {
	t.Helper()
	var e *apperr.Error
	require.True(t, errors.As(err, &e))
	require.True(t, errors.Is(err, apperr.ErrValidation))
	return e.Fields
}

func TestRegisterIdempotent(t *testing.T) {
	Register()
	Register()
}

func TestValidateUUID(t *testing.T) {
	assert.NoError(t, ValidateUUID("id", "00000000-0000-4000-8000-000000000000"))
	f := fields(t, ValidateUUID("id", "nope"))
	assert.Equal(t, "id", f[0].Field)
	assert.Error(t, ValidateUUID("id", ""))
}

func TestTags(t *testing.T) {
	assert.True(t, ValidTag("go"))
	assert.False(t, ValidTag("  "))
	assert.False(t, ValidTag("a,b"))
	assert.False(t, ValidTag(strings.Repeat("a", 51)))
	assert.True(t, ValidTagList("a, b"))
	assert.False(t, ValidTagList("a,,b"))
	assert.False(t, ValidTagList(strings.Repeat("a,", 20)+"a"))
}

func TestBindingValidators(t *testing.T) {
	Register()
	v := binding.Validator
	assert.NoError(t, v.ValidateStruct(models.ListTasksQuery{PageSize: 5, Status: "pending", SortOrder: "priority_asc", PageToken: "3", Tags: "a,b"}))
	for _, q := range []models.ListTasksQuery{
		{PageSize: 5, Status: "x"},
		{PageSize: 5, SortOrder: "x"},
		{PageSize: 5, PageToken: "x"},
		{PageSize: 5, PageToken: "-2"},
		{PageSize: 5, Tags: "a,"},
		{PageSize: 0},
	} {
		assert.Error(t, v.ValidateStruct(q), q)
	}
}

func TestTranslateFieldErrors(t *testing.T) {
	Register()
	err := Translate(binding.Validator.ValidateStruct(models.CreateTaskRequest{Priority: "x", Tags: []string{"a,b"}}))
	got := map[string]string{}
	for _, f := range fields(t, err) {
		got[f.Field] = f.Message
	}
	assert.Contains(t, got, "title")
	assert.Contains(t, got, "priority")
	assert.Contains(t, got, "tags[0]")

	err = Translate(binding.Validator.ValidateStruct(models.SearchTasksQuery{Query: strings.Repeat("a", 201), PageSize: 500}))
	got = map[string]string{}
	for _, f := range fields(t, err) {
		got[f.Field] = f.Message
	}
	assert.Contains(t, got["q"], "at most 200 characters")
	assert.Contains(t, got["page_size"], "at most 100")

	err = Translate(binding.Validator.ValidateStruct(models.CreateTaskRequest{Title: "ok", Tags: make([]string, 25)}))
	assert.NotEmpty(t, fields(t, err))

	err = Translate(binding.Validator.ValidateStruct(models.ListTasksQuery{PageSize: 0}))
	assert.Contains(t, fields(t, err)[0].Message, "at least 1")

	err = Translate(binding.Validator.ValidateStruct(models.ListTasksQuery{PageSize: 1, Status: "x", SortOrder: "y", PageToken: "z", Tags: ","}))
	assert.Len(t, fields(t, err), 4)

	err = Translate(binding.Validator.ValidateStruct(models.UpdateTaskStatusRequest{}))
	assert.Equal(t, "status", fields(t, err)[0].Field)
}

func TestTranslateDecodeErrors(t *testing.T) {
	assert.NoError(t, Translate(nil))

	var req models.CreateTaskRequest
	typeErr := json.Unmarshal([]byte(`{"title": 5}`), &req)
	f := fields(t, Translate(typeErr))
	assert.Equal(t, "title", f[0].Field)

	synErr := json.Unmarshal([]byte(`{`), &req)
	err := Translate(synErr)
	assert.Equal(t, "malformed JSON request body", err.Error())
	assert.Equal(t, "malformed JSON request body", Translate(io.EOF).Error())

	_, numErr := strconv.Atoi("x")
	assert.NotEmpty(t, fields(t, Translate(numErr)))

	err = Translate(errors.New("secret internals"))
	assert.Equal(t, "invalid request", err.Error())
	assert.True(t, errors.Is(err, apperr.ErrValidation))
}

func TestFieldNameFallback(t *testing.T) {
	assert.Equal(t, "title", fieldNameOf(models.CreateTaskRequest{}, "Title"))
	assert.Equal(t, "q", fieldNameOf(models.SearchTasksQuery{}, "Query"))
}

func fieldNameOf(v interface{}, name string) string {
	f, _ := reflectTypeOf(v).FieldByName(name)
	return fieldName(f)
}
func reflectTypeOf(v interface{}) reflect.Type { return reflect.TypeOf(v) }
