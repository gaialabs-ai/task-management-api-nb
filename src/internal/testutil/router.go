// Package testutil provides shared helpers for HTTP-level tests.
package testutil

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type routerConfig struct {
	middleware []gin.HandlerFunc
	logger     *slog.Logger
}

// RouterOption configures NewRouterWithOptions.
type RouterOption func(*routerConfig)

// WithMiddleware installs middleware before the routes are registered.
func WithMiddleware(m ...gin.HandlerFunc) RouterOption {
	return func(c *routerConfig) { c.middleware = append(c.middleware, m...) }
}

// WithLogger injects a logger into both the TaskService and the Handler.
func WithLogger(l *slog.Logger) RouterOption {
	return func(c *routerConfig) { c.logger = l }
}

// NewRouter builds a gin router in test mode wired to a fresh in-memory
// TaskService (which includes its seed data) via server.NewHandler. Optional
// middleware is installed before the routes are registered.
func NewRouter(t testing.TB, middleware ...gin.HandlerFunc) (*gin.Engine, *services.TaskService) {
	t.Helper()
	return NewRouterWithOptions(t, WithMiddleware(middleware...))
}

// NewRouterWithOptions is NewRouter with functional options, e.g. to inject a
// logger.
func NewRouterWithOptions(t testing.TB, opts ...RouterOption) (*gin.Engine, *services.TaskService) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	cfg := &routerConfig{}
	for _, o := range opts {
		o(cfg)
	}

	router := gin.New()
	router.Use(cfg.middleware...)

	var svcOpts []services.TaskServiceOption
	var handlerOpts []server.HandlerOption
	if cfg.logger != nil {
		svcOpts = append(svcOpts, services.WithLogger(cfg.logger))
		handlerOpts = append(handlerOpts, server.WithLogger(cfg.logger))
	}
	taskService := services.NewTaskService(svcOpts...)
	server.NewHandler(taskService, handlerOpts...).RegisterRoutes(router)
	return router, taskService
}

// ParseLogLines decodes newline-delimited JSON log output.
func ParseLogLines(t testing.TB, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		m := map[string]any{}
		require.NoError(t, json.Unmarshal([]byte(l), &m), l)
		out = append(out, m)
	}
	return out
}
