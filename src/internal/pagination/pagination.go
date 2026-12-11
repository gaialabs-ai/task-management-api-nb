// Package pagination provides page_size parsing, page_token encoding and
// validation, and deterministic sort helpers shared by the list endpoints.
//
// Page tokens are non-negative integer offsets (the long-standing format, kept
// for backward compatibility). Opaque base64url tokens wrapping an offset are
// also accepted on input.
package pagination

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	// DefaultPageSize is used when page_size is omitted.
	DefaultPageSize = 20
	// MaxPageSize is the largest accepted page_size.
	MaxPageSize = 100

	tokenPrefix = "offset:"
)

// Error is a validation failure for a pagination or sort parameter.
type Error struct {
	Field   string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string { return e.Field + " " + e.Message }

// ParsePageSize parses a raw page_size value. An empty value yields
// DefaultPageSize; anything that is not an integer in [1, MaxPageSize] is an
// error.
func ParsePageSize(raw string) (int, error) {
	if raw == "" {
		return DefaultPageSize, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, &Error{Field: "page_size", Message: "must be an integer"}
	}
	if n < 1 {
		return 0, &Error{Field: "page_size", Message: "must be at least 1"}
	}
	if n > MaxPageSize {
		return 0, &Error{Field: "page_size", Message: fmt.Sprintf("must be at most %d", MaxPageSize)}
	}
	return n, nil
}

// EncodePageToken returns the token for the given offset.
func EncodePageToken(offset int) string {
	return strconv.Itoa(offset)
}

// EncodeOpaquePageToken returns the opaque base64url form of the offset token.
func EncodeOpaquePageToken(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(tokenPrefix + strconv.Itoa(offset)))
}

// DecodePageToken returns the offset encoded in token. An empty token means
// offset 0. Both numeric offsets and opaque tokens are accepted;
// anything else, or a negative offset, is an error.
func DecodePageToken(token string) (int, error) {
	if token == "" {
		return 0, nil
	}
	invalid := &Error{Field: "page_token", Message: "is invalid"}

	if isDigits(token) {
		n, err := strconv.Atoi(token)
		if err != nil {
			return 0, invalid
		}
		return n, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, invalid
	}
	s := string(raw)
	if !strings.HasPrefix(s, tokenPrefix) {
		return 0, invalid
	}
	n, err := strconv.Atoi(strings.TrimPrefix(s, tokenPrefix))
	if err != nil || n < 0 {
		return 0, invalid
	}
	return n, nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// Slice returns the page of items starting at offset along with the token for
// the next page ("" when there is none). An offset past the end yields an
// empty, non-nil page.
func Slice[T any](items []T, offset, size int) ([]T, string) {
	if offset < 0 {
		offset = 0
	}
	if size <= 0 {
		size = DefaultPageSize
	}
	if offset >= len(items) {
		return []T{}, ""
	}
	end := offset + size
	if end > len(items) {
		end = len(items)
	}
	next := ""
	if end < len(items) {
		next = EncodePageToken(end)
	}
	return items[offset:end], next
}

// SortWithID sorts items by cmp (negative, zero or positive like strings.Compare)
// and breaks ties by ascending id, making the order deterministic even when
// items come from a map.
func SortWithID[T any](items []T, cmp func(a, b T) int, id func(T) string) {
	sort.SliceStable(items, func(i, j int) bool {
		if c := cmp(items[i], items[j]); c != 0 {
			return c < 0
		}
		return id(items[i]) < id(items[j])
	})
}

// Reverse wraps cmp so the primary ordering is descending.
func Reverse[T any](cmp func(a, b T) int) func(a, b T) int {
	return func(a, b T) int { return -cmp(a, b) }
}

// WriteError renders a pagination/sort validation failure as a 400 response
// using the API's JSON error envelope.
func WriteError(c *gin.Context, err error) {
	field, msg := "", err.Error()
	if pe, ok := err.(*Error); ok {
		field, msg = pe.Field, pe.Message
	}
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
		"error": gin.H{
			"code":    "VALIDATION_ERROR",
			"message": "query parameter validation failed",
			"details": []gin.H{{"field": field, "message": msg}},
		},
	})
}
