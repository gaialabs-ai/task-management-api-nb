package logging

import (
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	// HeaderRequestID is the request/response header carrying the request ID.
	HeaderRequestID = "X-Request-ID"
	// GinRequestIDKey is the gin.Context key under which the request ID is stored.
	GinRequestIDKey = "request_id"

	maxRequestIDLen = 128
)

// validRequestID accepts printable ASCII IDs of bounded length so that client
// supplied values cannot inject control characters into logs or headers.
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x21 || id[i] > 0x7e {
			return false
		}
	}
	return true
}

// RequestID reads X-Request-ID (or generates a UUID), echoes it on the
// response, and stores it plus a request-scoped logger (derived from logger
// with a request_id attribute) on both the gin context and the request context.
func RequestID(logger *slog.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		id := c.GetHeader(HeaderRequestID)
		if !validRequestID(id) {
			id = uuid.New().String()
		}

		c.Header(HeaderRequestID, id)
		c.Set(GinRequestIDKey, id)

		ctx := WithRequestID(c.Request.Context(), id)
		ctx = WithLogger(ctx, logger.With("request_id", id))
		c.Request = c.Request.WithContext(ctx)

		c.Next()
	}
}

// RequestLogger logs one metadata-only line per request after it completes.
func RequestLogger(logger *slog.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		level := slog.LevelInfo
		if status >= http.StatusInternalServerError {
			level = slog.LevelError
		}
		logger.Log(c.Request.Context(), level, "request completed",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", status,
			"latency", time.Since(start),
			"request_id", RequestIDFromContext(c.Request.Context()),
		)
	}
}

// Recovery recovers from panics, logs them (with stack) and responds with a
// generic 500 error body without leaking panic details.
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				logger.Error("panic recovered",
					"request_id", RequestIDFromContext(c.Request.Context()),
					"method", c.Request.Method,
					"path", c.Request.URL.Path,
					"panic", rec,
					"stack", string(debug.Stack()),
				)
				c.AbortWithStatusJSON(http.StatusInternalServerError, models.ErrorResponse{
					Error: models.ErrorDetail{
						Code:    "INTERNAL_ERROR",
						Message: "Internal server error",
					},
				})
			}
		}()
		c.Next()
	}
}
