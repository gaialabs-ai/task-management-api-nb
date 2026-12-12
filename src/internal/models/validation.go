package models

import (
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
)

// Limits shared by validation tags, the query validators and documentation.
const (
	MaxTags         = 20
	MaxTagLength    = 50
	MaxQueryTagsLen = 1000
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// RegisterValidators registers the custom validation tags used by the request
// models: notblank, pagetoken, tagslist and validdate.
func RegisterValidators(v *validator.Validate) error {
	for name, fn := range map[string]validator.Func{
		"notblank":  notBlank,
		"pagetoken": pageToken,
		"tagslist":  tagsList,
		"validdate": validDate,
	} {
		if err := v.RegisterValidation(name, fn); err != nil {
			return err
		}
	}
	return nil
}

// notBlank fails for strings that are empty or whitespace only.
func notBlank(fl validator.FieldLevel) bool {
	f := fl.Field()
	if f.Kind() != reflect.String {
		return true
	}
	return strings.TrimSpace(f.String()) != ""
}

// pageToken accepts a non-negative integer offset.
func pageToken(fl validator.FieldLevel) bool {
	n, err := strconv.Atoi(fl.Field().String())
	return err == nil && n >= 0
}

// tagsList validates a comma separated list of tags (query parameter form).
func tagsList(fl validator.FieldLevel) bool {
	raw := fl.Field().String()
	if len(raw) > MaxQueryTagsLen {
		return false
	}
	parts := strings.Split(raw, ",")
	if len(parts) > MaxTags {
		return false
	}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || len([]rune(p)) > MaxTagLength {
			return false
		}
	}
	return true
}

// validDate rejects the zero time (e.g. "0001-01-01T00:00:00Z").
func validDate(fl validator.FieldLevel) bool {
	t, ok := fl.Field().Interface().(time.Time)
	return ok && !t.IsZero()
}
