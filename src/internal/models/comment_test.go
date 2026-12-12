package models

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCreateCommentRequestValidate(t *testing.T) {
	tests := []struct {
		name string
		req  CreateCommentRequest
		want []string
	}{
		{"valid", CreateCommentRequest{Author: "bob", Body: "hi"}, nil},
		{"author at max", CreateCommentRequest{Author: strings.Repeat("a", MaxCommentAuthorLength), Body: "x"}, nil},
		{"author too long", CreateCommentRequest{Author: strings.Repeat("a", MaxCommentAuthorLength+1), Body: "x"}, []string{"author"}},
		{"body at max", CreateCommentRequest{Author: "a", Body: strings.Repeat("b", MaxCommentBodyLength)}, nil},
		{"body too long", CreateCommentRequest{Author: "a", Body: strings.Repeat("b", MaxCommentBodyLength+1)}, []string{"body"}},
		{"empty author", CreateCommentRequest{Body: "x"}, []string{"author"}},
		{"blank body", CreateCommentRequest{Author: "a", Body: "  \n"}, []string{"body"}},
		{"both empty", CreateCommentRequest{}, []string{"author", "body"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, fields(t, tt.req.Validate()))
		})
	}
}
