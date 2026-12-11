package pagination

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeSize(t *testing.T) {
	cases := map[int]int{-5: 20, 0: 20, 1: 1, 20: 20, 100: 100, 101: 100, 5000: 100}
	for in, want := range cases {
		assert.Equal(t, want, NormalizeSize(in), "size %d", in)
	}
}

func TestValidateSize(t *testing.T) {
	for _, ok := range []int{1, 50, 100} {
		assert.NoError(t, ValidateSize(ok))
	}
	for _, bad := range []int{-1, 0, 101} {
		assert.ErrorIs(t, ValidateSize(bad), ErrInvalidPageSize)
	}
}

func TestTokenRoundTrip(t *testing.T) {
	assert.Equal(t, "", EncodeToken(0))
	assert.Equal(t, "", EncodeToken(-3))
	assert.Equal(t, "42", EncodeToken(42))
	n, err := DecodeToken("42")
	require.NoError(t, err)
	assert.Equal(t, 42, n)
	n, err = DecodeToken("")
	require.NoError(t, err)
	assert.Equal(t, 0, n)
}

func TestDecodeTokenInvalid(t *testing.T) {
	for _, tok := range []string{"abc", "-1", "1.5", " 2", "+3", "99999999999999999999999", "2x"} {
		_, err := DecodeToken(tok)
		assert.ErrorIs(t, err, ErrInvalidToken, "token %q", tok)
	}
}

func TestPaginate(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}
	cases := []struct {
		name     string
		size     int
		token    string
		wantPage []int
		wantNext string
		wantErr  bool
	}{
		{"first page", 2, "", []int{1, 2}, "2", false},
		{"middle page", 2, "2", []int{3, 4}, "4", false},
		{"last partial page", 2, "4", []int{5}, "", false},
		{"exact fit no next", 5, "", items, "", false},
		{"default size", 0, "", items, "", false},
		{"size clamped", 1000, "", items, "", false},
		{"token at end", 2, "5", nil, "", false},
		{"token beyond end", 2, "999", nil, "", false},
		{"invalid token", 2, "abc", nil, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page, next, err := Paginate(items, tc.size, tc.token)
			if tc.wantErr {
				assert.ErrorIs(t, err, ErrInvalidToken)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantPage, page)
			assert.Equal(t, tc.wantNext, next)
		})
	}
	t.Run("empty input", func(t *testing.T) {
		page, next, err := Paginate([]int(nil), 10, "")
		require.NoError(t, err)
		assert.Empty(t, page)
		assert.Empty(t, next)
	})
}
