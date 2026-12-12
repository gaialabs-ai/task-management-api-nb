package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/rest/server"
	"github.com/gin-gonic/gin"
)

func main() {
	// Configure structured logging from LOG_LEVEL / LOG_FORMAT / GIN_MODE
	logger := logging.Setup()

	// Get port from environment or use default
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Set Gin mode based on environment
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.DebugMode)
	}

	// Initialize services
	taskService := services.NewTaskService()

	// Create Gin router with middleware and routes
	router := server.NewRouter(taskService, logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)

	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		stop()
		logger.Error("Failed to start server", slog.String("error", err.Error()))
		os.Exit(1)
	}

	if err := run(ctx, logger, ln, router, 5*time.Second); err != nil {
		stop()
		os.Exit(1)
	}
	stop()
}

// run serves handler on ln until ctx is cancelled, then shuts down gracefully.
func run(ctx context.Context, logger *slog.Logger, ln net.Listener, handler http.Handler, shutdownTimeout time.Duration) error {
	srv := &http.Server{Addr: ln.Addr().String(), Handler: handler}
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	errCh := make(chan error, 1)
	go func() {
		logger.Info("REST API server starting",
			slog.String("addr", srv.Addr),
			slog.String("health_url", "http://localhost:"+port+"/health"),
			slog.String("api_url", "http://localhost:"+port+"/api/v1/tasks"),
		)
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("Failed to start server", slog.String("error", err.Error()))
			return err
		}
		return nil
	case <-ctx.Done():
	}

	logger.Info("Shutting down server")

	// Graceful shutdown with timeout
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(sctx); err != nil {
		logger.Error("Server forced to shutdown", slog.String("error", err.Error()))
		return err
	}

	logger.Info("Server shutdown complete")
	return nil
}
