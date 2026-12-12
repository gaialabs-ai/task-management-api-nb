package pagination

import (
	"errors"
	"fmt"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type item struct {
	ID  string
	Key int64
}

var asc = Spec[item]{Name: "asc", Key: func(i item) int64 { return i.Key }, ID: func(i item) string { return i.ID }}
var desc = Spec[item]{Name: "desc", Key: asc.Key, ID: asc.ID, Desc: true}

func makeItems(n int) []item {
	items := make([]item, n)
	for i := range items {
		items[i] = item{ID: fmt.Sprintf("id-%03d", i), Key: int64(i / 3)} // many key ties
	}
	rand.Shuffle(n, func(i, j int) { items[i], items[j] = items[j], items[i] })
	return items
}

func TestCursorRoundTrip(t *testing.T) {
	c := Cursor{Sort: "created_at_asc", Key: -42, ID: "abc"}
	got, err := DecodeCursor(c.Encode())
	require.NoError(t, err)
	assert.Equal(t, c, got)
}

func TestDecodeCursorInvalid(t *testing.T) {
	for _, tok := range []string{"1", "abc", "!!!", "e30", "bm90LWpzb24"} {
		_, err := DecodeCursor(tok)
		assert.True(t, errors.Is(err, ErrInvalidToken), tok)
	}
}

func TestClampPageSize(t *testing.T) {
	assert.Equal(t, DefaultPageSize, ClampPageSize(0))
	assert.Equal(t, DefaultPageSize, ClampPageSize(-5))
	assert.Equal(t, 7, ClampPageSize(7))
	assert.Equal(t, MaxPageSize, ClampPageSize(1000))
}

func TestPaginate_FullTraversalNoDuplicatesOrGaps(t *testing.T) {
	for _, spec := range []Spec[item]{asc, desc} {
		for _, size := range []int{1, 2, 3, 7, 50, 100} {
			t.Run(fmt.Sprintf("%s/%d", spec.Name, size), func(t *testing.T) {
				items := makeItems(31)
				var seen []string
				token := ""
				for pages := 0; pages < 100; pages++ {
					p, err := Paginate(append([]item(nil), items...), spec, size, token)
					require.NoError(t, err)
					assert.Equal(t, 31, p.TotalCount)
					for _, it := range p.Items {
						seen = append(seen, it.ID)
					}
					if p.NextPageToken == "" {
						break
					}
					token = p.NextPageToken
				}
				require.Len(t, seen, 31)
				assert.Len(t, uniq(seen), 31)
			})
		}
	}
}

func TestPaginate_OrderStableAcrossCalls(t *testing.T) {
	a, _ := Paginate(makeItems(20), asc, 20, "")
	b, _ := Paginate(makeItems(20), asc, 20, "")
	assert.Equal(t, a.Items, b.Items)
	for i := 1; i < len(a.Items); i++ {
		p, c := a.Items[i-1], a.Items[i]
		assert.True(t, p.Key < c.Key || (p.Key == c.Key && p.ID < c.ID))
	}
}

func TestPaginate_DescOrdering(t *testing.T) {
	p, err := Paginate(makeItems(12), desc, 12, "")
	require.NoError(t, err)
	for i := 1; i < len(p.Items); i++ {
		a, b := p.Items[i-1], p.Items[i]
		assert.True(t, a.Key > b.Key || (a.Key == b.Key && a.ID < b.ID))
	}
}

func TestPaginate_MutationBetweenPages(t *testing.T) {
	items := makeItems(10)
	p1, err := Paginate(append([]item(nil), items...), asc, 4, "")
	require.NoError(t, err)
	require.Len(t, p1.Items, 4)

	// Delete an already-seen item and one not yet seen; insert items before
	// and after the cursor.
	var mutated []item
	deletedUnseen := ""
	for _, it := range items {
		if it.ID == p1.Items[0].ID {
			continue
		}
		mutated = append(mutated, it)
	}
	p2probe, _ := Paginate(append([]item(nil), mutated...), asc, 100, p1.NextPageToken)
	deletedUnseen = p2probe.Items[0].ID
	var final []item
	for _, it := range mutated {
		if it.ID != deletedUnseen {
			final = append(final, it)
		}
	}
	final = append(final, item{ID: "zzz-new", Key: 1000}, item{ID: "aaa-before", Key: -1})

	seen := map[string]bool{}
	for _, it := range p1.Items {
		seen[it.ID] = true
	}
	token := p1.NextPageToken
	for token != "" {
		p, err := Paginate(append([]item(nil), final...), asc, 4, token)
		require.NoError(t, err)
		for _, it := range p.Items {
			assert.False(t, seen[it.ID], "duplicate %s", it.ID)
			seen[it.ID] = true
		}
		token = p.NextPageToken
	}
	assert.True(t, seen["zzz-new"])
	assert.False(t, seen["aaa-before"], "item inserted before cursor is not revisited")
	assert.False(t, seen[deletedUnseen])
	for _, it := range final {
		if it.ID != "aaa-before" {
			assert.True(t, seen[it.ID], "gap: %s", it.ID)
		}
	}
}

func TestPaginate_EmptyAndExactBoundary(t *testing.T) {
	p, err := Paginate([]item{}, asc, 5, "")
	require.NoError(t, err)
	assert.Empty(t, p.Items)
	assert.Equal(t, "", p.NextPageToken)

	p, err = Paginate(makeItems(5), asc, 5, "")
	require.NoError(t, err)
	assert.Len(t, p.Items, 5)
	assert.Equal(t, "", p.NextPageToken, "no next token when exactly one full page")
}

func TestPaginate_TokenAtEndYieldsEmpty(t *testing.T) {
	items := makeItems(3)
	last := Cursor{Sort: "asc", Key: 1000, ID: "z"}.Encode()
	p, err := Paginate(items, asc, 5, last)
	require.NoError(t, err)
	assert.Empty(t, p.Items)
	assert.Equal(t, 3, p.TotalCount)
}

func TestPaginate_InvalidAndMismatchedTokens(t *testing.T) {
	_, err := Paginate(makeItems(3), asc, 2, "garbage")
	assert.ErrorIs(t, err, ErrInvalidToken)
	_, err = Paginate(makeItems(3), asc, 2, Cursor{Sort: "other", ID: "x"}.Encode())
	assert.ErrorIs(t, err, ErrInvalidToken)
}

func uniq(s []string) map[string]bool {
	m := map[string]bool{}
	for _, v := range s {
		m[v] = true
	}
	return m
}
