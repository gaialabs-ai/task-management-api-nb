// Package logging provides structured logging built on the standard library
// log/slog package: environment based configuration, context helpers for a
// request-scoped logger and request id, and Gin middleware that assigns or
// propagates X-Request-ID and emits one access log line per request.
//
// Request and response bodies, task descriptions, comment content and query
// string values are never logged by this package.
package logging

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// Environment variable names read by ConfigFromEnv.
const (
	EnvLogLevel  = "LOG_LEVEL"
	EnvLogFormat = "LOG_FORMAT"
	EnvGinMode   = "GIN_MODE"
)

// Supported output formats.
const (
	FormatJSON = "json"
	FormatText = "text"
)

// Config controls how the logger is built.
type Config struct {
	// Level is the minimum level that is emitted.
	Level slog.Level
	// Format is FormatJSON or FormatText.
	Format string
}

// ConfigFromEnv builds a Config from the process environment.
func ConfigFromEnv() Config {
	return ConfigFromLookup(os.Getenv)
}

// ConfigFromLookup builds a Config using the given environment lookup
// function (os.Getenv in production, a map lookup in tests).
//
// LOG_LEVEL accepts debug, info, warn (or warning) and error, case
// insensitively; anything else, or unset, yields info.
// LOG_FORMAT accepts json or text. When unset or invalid the format is json
// if GIN_MODE=release (production) and text otherwise. An explicit valid
// LOG_FORMAT always wins.
func ConfigFromLookup(get func(string) string) Config {
	cfg := Config{
		Level:  ParseLevel(get(EnvLogLevel)),
		Format: ParseFormat(get(EnvLogFormat)),
	}
	if cfg.Format == "" {
		if strings.EqualFold(strings.TrimSpace(get(EnvGinMode)), "release") {
			cfg.Format = FormatJSON
		} else {
			cfg.Format = FormatText
		}
	}
	return cfg
}

// ParseLevel converts a level name to a slog.Level, defaulting to info.
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// ParseFormat normalizes a format name. It returns "" when s is not a
// recognized format so callers can apply an environment based default.
func ParseFormat(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case FormatJSON:
		return FormatJSON
	case FormatText:
		return FormatText
	default:
		return ""
	}
}

// NewLogger builds a logger writing to w according to cfg.
func NewLogger(w io.Writer, cfg Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.Level}
	var h slog.Handler
	if cfg.Format == FormatJSON {
		h = slog.NewJSONHandler(w, opts)
	} else {
		h = slog.NewTextHandler(w, opts)
	}
	return slog.New(h)
}

// Setup builds a logger from the environment, writing to stdout, installs it
// as the slog default and returns it.
func Setup() *slog.Logger {
	logger := NewLogger(os.Stdout, ConfigFromEnv())
	slog.SetDefault(logger)
	return logger
}
