package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/config"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
)

func main() {
	// Get port from environment or use default
	cfg := config.Load()
	port := cfg.Port

	logger := logging.New(os.Stderr, cfg.LogLevel, cfg.LogFormat)
	slog.SetDefault(logger)

	// Set Gin mode based on environment
	mode := cfg.GinMode
	if mode == "" {
		mode = gin.DebugMode
	}
	gin.SetMode(mode)

	// Create Gin router
	router := gin.New()
	
	// Add middleware
	router.Use(logging.RequestIDMiddleware())
	router.Use(logging.AccessLogMiddleware(logger))
	router.Use(logging.RecoveryMiddleware(logger))
	router.Use(server.CORSMiddleware())

	// Initialize services
	taskService := services.NewTaskService(services.WithLogger(logger))

	// Initialize handlers
	handler := server.NewHandler(taskService, server.WithLogger(logger))
	handler.RegisterRoutes(router)

	// Create HTTP server
	srv := &http.Server{
		Addr:    ":" + port,
		Handler: router,
	}

	// Start server in a goroutine
	go func() {
		logger.Info("REST API server starting", "port", port,
			"health_url", "http://localhost:"+port+"/health",
			"api_url", "http://localhost:"+port+"/api/v1/tasks")
		
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("failed to start server", "error", err)
			os.Exit(1)
		}
	}()

	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	
	logger.Info("shutting down server")

	// Graceful shutdown with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("server forced to shutdown", "error", err)
		cancel()
		os.Exit(1)
	}

	logger.Info("server shutdown complete")
}
