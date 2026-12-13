package server

import (
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

// NewRouter builds the fully wired Gin engine (middleware plus routes). It is
// used by main and by tests. Any extra middleware is installed first, ahead of
// recovery and CORS.
func NewRouter(taskService *services.TaskService, middleware ...gin.HandlerFunc) *gin.Engine {
	router := gin.New()
	router.Use(middleware...)
	router.Use(gin.Recovery())
	router.Use(corsMiddleware())

	NewHandler(taskService).RegisterRoutes(router)
	return router
}
