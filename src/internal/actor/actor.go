// Package actor carries the identity of the caller (the X-Actor header) through
// request contexts so services can attribute mutations.
package actor

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	// HeaderActor is the request header naming the caller.
	HeaderActor = "X-Actor"
	// Default is used when no actor is supplied.
	Default = "system"
	// maxLen bounds the stored actor name.
	maxLen = 128
)

type ctxKey struct{}

// WithActor returns a context carrying the actor name.
func WithActor(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, ctxKey{}, name)
}

// FromContext returns the actor stored in ctx, or Default.
func FromContext(ctx context.Context) string {
	if ctx != nil {
		if name, ok := ctx.Value(ctxKey{}).(string); ok && name != "" {
			return name
		}
	}
	return Default
}

// sanitize trims whitespace, drops control characters and bounds the length.
func sanitize(name string) string {
	name = strings.TrimSpace(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if len(name) > maxLen {
		name = name[:maxLen]
	}
	return name
}

// Middleware stores the X-Actor header value (default "system") on the request
// context.
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		name := sanitize(c.GetHeader(HeaderActor))
		if name == "" {
			name = Default
		}
		c.Request = c.Request.WithContext(WithActor(c.Request.Context(), name))
		c.Next()
	}
}
