// Package testutil provides shared helpers for HTTP-level tests.
package testutil

import (
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
)

// NewRouter builds a gin router in test mode wired to a fresh in-memory
// TaskService (which includes its seed data) via server.NewHandler. Optional
// middleware is installed before the routes are registered.
func NewRouter(t testing.TB, middleware ...gin.HandlerFunc) (*gin.Engine, *services.TaskService) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	router := gin.New()
	router.Use(middleware...)

	taskService := services.NewTaskService()
	server.NewHandler(taskService).RegisterRoutes(router)
	return router, taskService
}
