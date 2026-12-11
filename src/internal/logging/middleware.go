package logging

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// AccessLogMiddleware logs one line per request after it completes: method,
// path (without query string), status, latency and request ID. Request/response
// bodies, query values and client addresses are never logged. Place it after
// RequestIDMiddleware and before RecoveryMiddleware so panics log as 500.
func AccessLogMiddleware(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		}
		FromContext(c.Request.Context(), logger).LogAttrs(c.Request.Context(), level, "http request",
			slog.String("method", c.Request.Method),
			slog.String("path", c.Request.URL.Path),
			slog.Int("status", status),
			slog.Duration("latency", time.Since(start)),
		)
	}
}

// RecoveryMiddleware recovers from panics, logs them with a stack trace at
// error level and responds 500 with an empty body, matching gin.Recovery().
// Broken-pipe/connection-reset panics are logged at warn level without a stack
// and no response is written.
func RecoveryMiddleware(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			if isBrokenPipe(rec) {
				FromContext(c.Request.Context(), logger).LogAttrs(c.Request.Context(), slog.LevelWarn, "panic recovered",
					slog.Any("panic", rec),
					slog.String("method", c.Request.Method),
					slog.String("path", c.Request.URL.Path),
				)
				if err, ok := rec.(error); ok {
					_ = c.Error(err)
				}
				c.Abort()
				return
			}
			FromContext(c.Request.Context(), logger).LogAttrs(c.Request.Context(), slog.LevelError, "panic recovered",
				slog.Any("panic", rec),
				slog.String("method", c.Request.Method),
				slog.String("path", c.Request.URL.Path),
				slog.String("stack", string(debug.Stack())),
			)
			if c.Writer.Written() {
				c.Abort()
				return
			}
			c.AbortWithStatus(http.StatusInternalServerError)
		}()
		c.Next()
	}
}

// isBrokenPipe reports whether a recovered panic is a broken pipe or
// connection reset, mirroring gin.Recovery().
func isBrokenPipe(rec any) bool {
	ne, ok := rec.(*net.OpError)
	if !ok {
		return false
	}
	var se *os.SyscallError
	if errors.As(ne, &se) {
		s := strings.ToLower(se.Error())
		return strings.Contains(s, "broken pipe") || strings.Contains(s, "connection reset by peer")
	}
	return false
}
