package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/notify"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
)

func main() {
	// Get port from environment or use default
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Set Gin mode based on environment
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.DebugMode)
	}

	// Create Gin router
	router := gin.New()
	
	// Add middleware
	router.Use(gin.Logger())
	router.Use(gin.Recovery())
	router.Use(corsMiddleware())

	// Initialize services
	taskService := services.NewTaskService()

	// Load and validate notification config; never log the API key
	notifyCfg, err := notify.LoadConfig()
	if err != nil {
		log.Fatalf("Invalid notification configuration: %v", err)
	}
	log.Printf("Notification config: %v", notifyCfg)

	// Initialize handlers
	handler := server.NewHandler(taskService,
		server.WithNotifier(notify.New(notifyCfg)),
		server.WithNotifyTimeout(notifyCfg.Budget()),
	)
	handler.RegisterRoutes(router)

	// Create HTTP server
	srv := &http.Server{
		Addr:    ":" + port,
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

	// Stop accepting HTTP requests first
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	shutdownFailed := false
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("Server forced to shutdown: %v", err)
		shutdownFailed = true
	}

	// Then drain in-flight notifications with a bounded timeout
	drainCtx, drainCancel := context.WithTimeout(context.Background(), drainTimeout(notifyCfg))
	defer drainCancel()
	if err := handler.Shutdown(drainCtx); err != nil {
		log.Printf("Notification drain incomplete: %v", err)
	}

	if shutdownFailed {
		// Deferred calls do not run on os.Exit.
		cancel()
		drainCancel()
		os.Exit(1)
	}

	log.Println("Server shutdown complete")
}

// maxDrainTimeout is a shutdown-only ceiling on top of notify.Config.Budget().
const maxDrainTimeout = 30 * time.Second

// drainTimeout bounds how long shutdown waits for notifications.
func drainTimeout(cfg notify.Config) time.Duration {
	return min(cfg.Budget(), maxDrainTimeout)
}

// corsMiddleware adds CORS headers to responses
func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization")
		
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		
		c.Next()
	}
}