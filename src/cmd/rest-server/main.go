package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/cloudstreet-dev/task-management-api-nb/internal/config"
	"github.com/cloudstreet-dev/task-management-api-nb/internal/services"
	"github.com/cloudstreet-dev/task-management-api-nb/rest/server"
	"github.com/gin-gonic/gin"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Invalid configuration: %v", err)
	}
	port := strconv.Itoa(cfg.Port)

	// GIN_MODE defaults to release (see internal/config); debug is only
	// used when explicitly requested.
	gin.SetMode(cfg.GinMode)

	// Create Gin router
	router := gin.New()

	// Add middleware
	router.Use(gin.Logger())
	router.Use(gin.Recovery())
	router.Use(server.CORS(cfg.CORSAllowedOrigin))

	// Initialize services
	taskService := services.NewTaskService()
	commentService := services.NewCommentService(taskService)

	// Initialize handlers
	handler := server.NewHandler(taskService, commentService)
	handler.RegisterRoutes(router)

	// Create HTTP server
	srv := &http.Server{
		Addr:    cfg.Addr(),
		Handler: router,
	}

	// Start server in a goroutine
	go func() {
		fmt.Printf("REST API server starting on http://localhost:%s\n", port)
		fmt.Printf("Health check: http://localhost:%s/health\n", port)
		fmt.Printf("API endpoint: http://localhost:%s/api/v1/tasks\n", port)

		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")

	// Graceful shutdown with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatal("Server forced to shutdown:", err)
	}

	log.Println("Server shutdown complete")
}
