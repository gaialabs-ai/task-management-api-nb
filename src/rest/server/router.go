package server

import (
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/apierror"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

// NewRouter builds the gin engine with JSON error handling (panic recovery,
// 404 and 405) and all API routes registered. Any extra middleware (logger,
// CORS, ...) is installed before the recovery middleware and routes.
func NewRouter(taskService *services.TaskService, middleware ...gin.HandlerFunc) *gin.Engine {
	apierror.RegisterGinValidators()

	router := gin.New()
	router.HandleMethodNotAllowed = true
	router.Use(middleware...)
	router.Use(apierror.Recovery())
	router.NoRoute(apierror.NoRoute)
	router.NoMethod(apierror.NoMethod)

	NewHandler(taskService).RegisterRoutes(router)
	return router
}
