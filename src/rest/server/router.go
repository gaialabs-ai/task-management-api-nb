package server

import (
	"log/slog"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/audit"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

// NewRouter builds a fully configured Gin engine: middleware (request-id and
// slog request logging, slog recovery, X-Actor capture, CORS) and all routes (health + API v1)
// backed by the given task service. A nil logger falls back to slog.Default().
// It does not start a listener, so it can be used with
// httptest in tests as well as by main.
func NewRouter(taskService *services.TaskService, logger *slog.Logger) *gin.Engine {
	router := gin.New()

	// Add middleware
	router.Use(logging.Middleware(logger))
	router.Use(logging.Recovery())
	router.Use(audit.Middleware())
	router.Use(corsMiddleware())

	// Initialize handlers and register routes
	handler := NewHandler(taskService)
	handler.RegisterRoutes(router)

	return router
}

// corsMiddleware adds CORS headers to responses
func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-Actor")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}
