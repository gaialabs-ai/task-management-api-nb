package logging

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	// HeaderRequestID is the request/response header carrying the request id.
	HeaderRequestID = "X-Request-ID"

	// GinLoggerKey is the gin context key holding the request-scoped logger.
	GinLoggerKey = "logging.logger"
	// GinRequestIDKey is the gin context key holding the request id.
	GinRequestIDKey = "logging.request_id"

	maxRequestIDLen = 128
)

// validRequestID reports whether a client supplied id is safe to echo and log:
// 1..128 printable, non-space ASCII characters.
func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x21 || id[i] > 0x7e {
			return false
		}
	}
	return true
}

// FromGin returns the request-scoped logger stored by Middleware, falling
// back to the logger in the request context and finally slog.Default().
func FromGin(c *gin.Context) *slog.Logger {
	if v, ok := c.Get(GinLoggerKey); ok {
		if l, ok := v.(*slog.Logger); ok && l != nil {
			return l
		}
	}
	return FromContext(c.Request.Context())
}

// Middleware assigns or propagates X-Request-ID, stores a request-scoped
// logger (carrying request_id) in both the gin context and the request's
// context.Context, and logs one line per request after the handlers ran with
// method, path (no query string), status, latency and request_id. Bodies and
// query values are never logged.
func Middleware(logger *slog.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		start := time.Now()

		id := c.GetHeader(HeaderRequestID)
		if !validRequestID(id) {
			id = uuid.NewString()
		}
		c.Header(HeaderRequestID, id)

		reqLogger := logger.With(slog.String("request_id", id))
		c.Set(GinLoggerKey, reqLogger)
		c.Set(GinRequestIDKey, id)

		ctx := WithRequestID(WithLogger(c.Request.Context(), reqLogger), id)
		c.Request = c.Request.WithContext(ctx)

		path := c.Request.URL.Path
		method := c.Request.Method

		c.Next()

		status := c.Writer.Status()
		level := slog.LevelInfo
		switch {
		case status >= http.StatusInternalServerError:
			level = slog.LevelError
		case status >= http.StatusBadRequest:
			level = slog.LevelWarn
		}
		reqLogger.LogAttrs(c.Request.Context(), level, "http request",
			slog.String("method", method),
			slog.String("path", path),
			slog.Int("status", status),
			slog.Duration("latency", time.Since(start)),
		)
	}
}

// Recovery is a slog-based replacement for gin.Recovery(). A panic in a later
// handler is logged at error level (with request_id and stack trace) and a 500
// response using the standard ErrorResponse envelope is returned. Place it
// after Middleware so the request-scoped logger is available.
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if err, ok := rec.(error); ok && err == http.ErrAbortHandler {
				// Let net/http abort the connection silently.
				panic(rec)
			}
			FromGin(c).LogAttrs(c.Request.Context(), slog.LevelError, "panic recovered",
				slog.String("panic", fmt.Sprint(rec)),
				slog.String("stack", string(debug.Stack())),
			)
			c.AbortWithStatusJSON(http.StatusInternalServerError, models.ErrorResponse{
				Error: models.ErrorDetail{
					Code:    "INTERNAL_ERROR",
					Message: "Internal server error",
				},
			})
		}()
		c.Next()
	}
}
