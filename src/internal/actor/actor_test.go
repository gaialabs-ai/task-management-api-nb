package actor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestFromContextDefault(t *testing.T) {
	if got := FromContext(context.Background()); got != Default {
		t.Errorf("got %q", got)
	}
	if got := FromContext(WithActor(context.Background(), "x")); got != "x" {
		t.Errorf("got %q", got)
	}
}

func TestMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	r.GET("/", func(c *gin.Context) { c.String(200, FromContext(c.Request.Context())) })

	tests := []struct{ name, header, want string }{
		{"absent", "", "system"},
		{"blank", "   ", "system"},
		{"value", " alice ", "alice"},
		{"too long", strings.Repeat("a", 500), strings.Repeat("a", maxLen)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.header != "" {
				req.Header.Set(HeaderActor, tc.header)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Body.String() != tc.want {
				t.Errorf("got %q want %q", w.Body.String(), tc.want)
			}
		})
	}
}
