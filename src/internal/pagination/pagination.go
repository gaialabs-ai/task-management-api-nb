// Package pagination provides opaque keyset (cursor) pagination over an
// in-memory slice. Items are ordered by a numeric sort key plus an id
// tie-break, so the order is deterministic and a cursor stays valid when other
// items are created, deleted or mutated between page requests.
//
// The helper is generic over the item type: callers supply a Spec with a key
// extractor and an id extractor. It is reused by tasks, search and (later)
// audit events.
package pagination

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

const (
	// DefaultPageSize is used when the caller does not supply a page size.
	DefaultPageSize = 20
	// MaxPageSize is the largest page size a caller may receive.
	MaxPageSize = 100
)

// ErrInvalidToken is returned (wrapped) for malformed or mismatched page tokens.
var ErrInvalidToken = errors.New("invalid page_token")

// Cursor is the decoded content of a page token: the sort key and id of the
// last item on the previous page, and the name of the ordering it belongs to.
type Cursor struct {
	Sort string `json:"s"`
	Key  int64  `json:"k"`
	ID   string `json:"i"`
}

// Encode returns the opaque URL-safe token for the cursor.
func (c Cursor) Encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor parses an opaque token. Any failure wraps ErrInvalidToken.
func DecodeCursor(token string) (Cursor, error) {
	var c Cursor
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return c, fmt.Errorf("%w: not a valid cursor", ErrInvalidToken)
	}
	if err := json.Unmarshal(raw, &c); err != nil || c.ID == "" {
		return Cursor{}, fmt.Errorf("%w: not a valid cursor", ErrInvalidToken)
	}
	return c, nil
}

// ClampPageSize returns def for n <= 0 and max for n > max.
func ClampPageSize(n int) int {
	if n <= 0 {
		return DefaultPageSize
	}
	if n > MaxPageSize {
		return MaxPageSize
	}
	return n
}

// Spec describes the ordering of a collection of T.
type Spec[T any] struct {
	// Name identifies the ordering; it is embedded in cursors so a token cannot
	// be replayed against a different sort order.
	Name string
	// Key returns the primary sort key of an item.
	Key func(T) int64
	// ID returns the unique, immutable id used as the tie-break (ascending).
	ID func(T) string
	// Desc sorts the primary key descending (ids stay ascending).
	Desc bool
}

// before reports whether (k1,id1) sorts strictly before (k2,id2).
func (s Spec[T]) before(k1 int64, id1 string, k2 int64, id2 string) bool {
	if k1 != k2 {
		if s.Desc {
			return k1 > k2
		}
		return k1 < k2
	}
	return id1 < id2
}

// Sort orders items in place by the spec (primary key, then id).
func (s Spec[T]) Sort(items []T) {
	sort.SliceStable(items, func(i, j int) bool {
		return s.before(s.Key(items[i]), s.ID(items[i]), s.Key(items[j]), s.ID(items[j]))
	})
}

// Page is one page of results.
type Page[T any] struct {
	Items         []T
	NextPageToken string
	// TotalCount is the number of items in the whole (filtered) collection.
	TotalCount int
}

// Paginate sorts items per spec and returns the page following token (or the
// first page when token is empty). pageSize is clamped. The input slice is
// sorted in place. An invalid token yields an error wrapping ErrInvalidToken.
func Paginate[T any](items []T, spec Spec[T], pageSize int, token string) (Page[T], error) {
	pageSize = ClampPageSize(pageSize)

	start := 0
	spec.Sort(items)
	if token != "" {
		c, err := DecodeCursor(token)
		if err != nil {
			return Page[T]{}, err
		}
		if c.Sort != spec.Name {
			return Page[T]{}, fmt.Errorf("%w: token does not match the requested sort order", ErrInvalidToken)
		}
		// First item strictly after the cursor position.
		start = sort.Search(len(items), func(i int) bool {
			return spec.before(c.Key, c.ID, spec.Key(items[i]), spec.ID(items[i]))
		})
	}

	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}

	p := Page[T]{TotalCount: len(items)}
	if start < end {
		p.Items = items[start:end]
	}
	if end < len(items) && end > start {
		last := items[end-1]
		p.NextPageToken = Cursor{Sort: spec.Name, Key: spec.Key(last), ID: spec.ID(last)}.Encode()
	}
	return p, nil
}
