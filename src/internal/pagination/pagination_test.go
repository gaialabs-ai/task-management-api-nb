package pagination_test

import (
	"encoding/base64"
	"strconv"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/pagination"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePageSize(t *testing.T) {
	tests := []struct {
		raw     string
		want    int
		wantErr string
	}{
		{raw: "", want: 20},
		{raw: "1", want: 1},
		{raw: "100", want: 100},
		{raw: "0", wantErr: "must be at least 1"},
		{raw: "-5", wantErr: "must be at least 1"},
		{raw: "101", wantErr: "must be at most 100"},
		{raw: "abc", wantErr: "must be an integer"},
	}
	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := pagination.ParsePageSize(tc.raw)
			if tc.wantErr != "" {
				var pe *pagination.Error
				require.ErrorAs(t, err, &pe)
				assert.Equal(t, "page_size", pe.Field)
				assert.Equal(t, tc.wantErr, pe.Message)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestPageTokenRoundTripAndLegacy(t *testing.T) {
	for _, offset := range []int{0, 1, 20, 12345} {
		got, err := pagination.DecodePageToken(pagination.EncodePageToken(offset))
		require.NoError(t, err)
		assert.Equal(t, offset, got)

		got, err = pagination.DecodePageToken(base64.RawURLEncoding.EncodeToString([]byte("offset:"+strconv.Itoa(offset))))
		require.NoError(t, err)
		assert.Equal(t, offset, got)
	}

	got, err := pagination.DecodePageToken("")
	require.NoError(t, err)
	assert.Equal(t, 0, got)

	got, err = pagination.DecodePageToken("7")
	require.NoError(t, err)
	assert.Equal(t, 7, got)
}

func TestDecodePageTokenInvalid(t *testing.T) {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for name, token := range map[string]string{
		"garbage":         "not a token!",
		"negative legacy": "-1",
		"wrong prefix":    enc("skip:3"),
		"negative opaque": enc("offset:-3"),
		"non numeric":     enc("offset:abc"),
		"overflow":        "99999999999999999999999",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := pagination.DecodePageToken(token)
			var pe *pagination.Error
			require.ErrorAs(t, err, &pe)
			assert.Equal(t, "page_token", pe.Field)
		})
	}
}

func TestSlice(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}

	page, next := pagination.Slice(items, 0, 2)
	assert.Equal(t, []int{1, 2}, page)
	off, err := pagination.DecodePageToken(next)
	require.NoError(t, err)
	assert.Equal(t, 2, off)

	page, next = pagination.Slice(items, 4, 2)
	assert.Equal(t, []int{5}, page)
	assert.Empty(t, next)

	page, next = pagination.Slice(items, 5, 2)
	assert.NotNil(t, page)
	assert.Empty(t, page)
	assert.Empty(t, next)

	page, next = pagination.Slice(items, 99, 2)
	assert.Empty(t, page)
	assert.Empty(t, next)
}

func TestSortWithIDTieBreaker(t *testing.T) {
	type item struct {
		id  string
		key int
	}
	items := []item{{"c", 1}, {"a", 2}, {"b", 1}, {"d", 2}}
	id := func(i item) string { return i.id }
	cmp := func(a, b item) int { return a.key - b.key }

	pagination.SortWithID(items, cmp, id)
	assert.Equal(t, []item{{"b", 1}, {"c", 1}, {"a", 2}, {"d", 2}}, items)

	pagination.SortWithID(items, pagination.Reverse(cmp), id)
	assert.Equal(t, []item{{"a", 2}, {"d", 2}, {"b", 1}, {"c", 1}}, items)
}
