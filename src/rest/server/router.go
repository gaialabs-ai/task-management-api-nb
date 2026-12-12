package server

import (
	"log/slog"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/actor"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

// NewRouter builds the fully wired Gin engine: middleware (request ID, request
// logging, panic recovery, CORS) and all API routes. It is used by main and by
// tests (via httptest) so both exercise the same wiring.
func NewRouter(logger *slog.Logger, taskService *services.TaskService, auditService *services.AuditService) *gin.Engine {
	router := gin.New()
	router.Use(logging.RequestID(logger))
	router.Use(logging.RequestLogger(logger))
	router.Use(logging.Recovery(logger))
	router.Use(actor.Middleware())
	router.Use(CORSMiddleware())

	handler := NewHandler(taskService, auditService)
	handler.RegisterRoutes(router)

	return router
}

// CORSMiddleware adds CORS headers to responses and answers preflight requests.
func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-Actor, X-Request-ID")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}
