// Package pagination provides opaque cursor tokens, page-size validation and a
// generic Paginate helper shared by every list endpoint (tasks, search,
// comments and, later, audit entries).
package pagination

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	// DefaultPageSize is used when the caller does not specify a page size.
	DefaultPageSize = 20
	// MaxPageSize is the largest page size a caller may request.
	MaxPageSize = 100
)

// ValidationError reports an invalid pagination or filter parameter. Handlers
// map it to HTTP 400.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid %s: %s", e.Field, e.Message)
}

// NewValidationError builds a ValidationError for the given parameter.
func NewValidationError(field, message string) *ValidationError {
	return &ValidationError{Field: field, Message: message}
}

// IsValidationError reports whether err is (or wraps) a ValidationError.
func IsValidationError(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve)
}

// cursor is the decoded content of a page token. Position is resolved by the
// last returned key first (stable under concurrent inserts/deletes) and falls
// back to Offset when that key no longer exists.
type cursor struct {
	Offset      int    `json:"o"`
	LastKey     string `json:"k"`
	Fingerprint string `json:"f"`
}

// Fingerprint summarises the filters and sort order of a listing so a token
// issued for one query cannot be replayed against another.
func Fingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:6])
}

// EncodeToken builds an opaque base64url token.
func EncodeToken(offset int, lastKey, fingerprint string) string {
	raw, _ := json.Marshal(cursor{Offset: offset, LastKey: lastKey, Fingerprint: fingerprint})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeToken parses a token and verifies it belongs to the given fingerprint.
// An empty token decodes to the start of the listing.
func DecodeToken(token, fingerprint string) (offset int, lastKey string, err error) {
	if token == "" {
		return 0, "", nil
	}
	raw, derr := base64.RawURLEncoding.DecodeString(token)
	if derr != nil {
		return 0, "", NewValidationError("page_token", "malformed token")
	}
	var c cursor
	if jerr := json.Unmarshal(raw, &c); jerr != nil || c.Offset < 0 {
		return 0, "", NewValidationError("page_token", "malformed token")
	}
	if c.Fingerprint != fingerprint {
		return 0, "", NewValidationError("page_token", "token does not match the current filters or sort order")
	}
	return c.Offset, c.LastKey, nil
}

// NormalizePageSize applies the default for 0 and rejects out-of-range values.
func NormalizePageSize(size int) (int, error) {
	if size == 0 {
		return DefaultPageSize, nil
	}
	if size < 1 || size > MaxPageSize {
		return 0, NewValidationError("page_size", fmt.Sprintf("must be between 1 and %d", MaxPageSize))
	}
	return size, nil
}

// Page is one slice of a listing.
type Page[T any] struct {
	Items     []T
	NextToken string
	Total     int
}

// Paginate slices an already filtered and deterministically sorted list.
// key must return a unique, stable identifier for an item (e.g. its ID);
// fingerprint identifies the filters/sort that produced items.
func Paginate[T any](items []T, pageSize int, token, fingerprint string, key func(T) string) (Page[T], error) {
	size, err := NormalizePageSize(pageSize)
	if err != nil {
		return Page[T]{}, err
	}
	offset, lastKey, err := DecodeToken(token, fingerprint)
	if err != nil {
		return Page[T]{}, err
	}

	start := offset
	if lastKey != "" {
		for i, it := range items {
			if key(it) == lastKey {
				start = i + 1
				break
			}
		}
	}
	if start > len(items) {
		start = len(items)
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}

	page := Page[T]{Items: make([]T, 0, end-start), Total: len(items)}
	page.Items = append(page.Items, items[start:end]...)
	if end < len(items) {
		page.NextToken = EncodeToken(end, key(items[end-1]), fingerprint)
	}
	return page, nil
}
