package audit

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
)

// HeaderActor is the request header naming who performs the request.
const HeaderActor = "X-Actor"

const maxActorLen = 128

type ctxKey struct{}

// WithActor returns a copy of ctx carrying the actor.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, ctxKey{}, actor)
}

// ActorFromContext returns the actor stored in ctx, or DefaultActor.
func ActorFromContext(ctx context.Context) string {
	if ctx != nil {
		if a, ok := ctx.Value(ctxKey{}).(string); ok && a != "" {
			return a
		}
	}
	return DefaultActor
}

// normalizeActor trims the header value and falls back to DefaultActor when it
// is empty, too long or contains control characters.
func normalizeActor(raw string) string {
	actor := strings.TrimSpace(raw)
	if actor == "" || len(actor) > maxActorLen {
		return DefaultActor
	}
	for _, r := range actor {
		if r < 0x20 || r == 0x7f {
			return DefaultActor
		}
	}
	return actor
}

// Middleware stores the X-Actor header value (default "anonymous") in the
// request context so the service layer can attribute audit events.
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		actor := normalizeActor(c.GetHeader(HeaderActor))
		c.Request = c.Request.WithContext(WithActor(c.Request.Context(), actor))
		c.Next()
	}
}
