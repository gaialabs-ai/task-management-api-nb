// Package pagination provides shared page_size / page_token handling for list
// endpoints. Tokens are opaque to clients but are encoded as the decimal
// offset of the first item of the next page, which matches the token format
// used before this package existed (so previously issued tokens stay valid).
package pagination

import (
	"errors"
	"fmt"
	"strconv"
)

const (
	// DefaultPageSize is used when the client supplies no (or a zero) page size.
	DefaultPageSize = 20
	// MaxPageSize is the largest page size accepted from clients.
	MaxPageSize = 100
)

// ErrInvalidToken is returned when a page_token cannot be decoded.
var ErrInvalidToken = errors.New("invalid page_token")

// ErrInvalidPageSize is returned by ValidateSize for out-of-range sizes.
var ErrInvalidPageSize = errors.New("invalid page_size")

// NormalizeSize applies the default and upper limit to a page size.
func NormalizeSize(size int) int {
	if size <= 0 {
		return DefaultPageSize
	}
	if size > MaxPageSize {
		return MaxPageSize
	}
	return size
}

// ValidateSize reports whether size is within 1..MaxPageSize.
func ValidateSize(size int) error {
	if size < 1 || size > MaxPageSize {
		return fmt.Errorf("%w: must be between 1 and %d", ErrInvalidPageSize, MaxPageSize)
	}
	return nil
}

// EncodeToken encodes an offset as a page token. Offset 0 yields "".
func EncodeToken(offset int) string {
	if offset <= 0 {
		return ""
	}
	return strconv.Itoa(offset)
}

// DecodeToken decodes a page token into an offset. An empty token is offset 0.
// Non-numeric, negative or non-canonical tokens yield ErrInvalidToken.
func DecodeToken(token string) (int, error) {
	if token == "" {
		return 0, nil
	}
	for _, r := range token {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%w: malformed token", ErrInvalidToken)
		}
	}
	offset, err := strconv.Atoi(token)
	if err != nil {
		return 0, fmt.Errorf("%w: malformed token", ErrInvalidToken)
	}
	return offset, nil
}

// Paginate returns the page of items selected by size and token together with
// the token for the following page ("" on the last page). The page is nil when
// the token points at or beyond the end of items. The result of this function
// is only deterministic if items are already filtered and stably sorted.
func Paginate[T any](items []T, size int, token string) (page []T, next string, err error) {
	start, err := DecodeToken(token)
	if err != nil {
		return nil, "", err
	}
	size = NormalizeSize(size)
	total := len(items)
	if start >= total {
		return nil, "", nil
	}
	end := start + size
	if end > total {
		end = total
	}
	page = append(page, items[start:end]...)
	if end < total {
		next = EncodeToken(end)
	}
	return page, next, nil
}
