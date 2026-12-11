// Package logging provides structured logging built on log/slog together with
// Gin middleware for request IDs, access logs and panic recovery.
//
// The package is intentionally independent of the rest of the application: it
// takes plain arguments and imports no application packages.
package logging

import (
	"io"
	"log/slog"
	"strings"
)

// ParseLevel converts a textual level (debug, info, warn, warning, error) to a
// slog.Level. Unknown or empty values fall back to info.
func ParseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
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

// New builds a logger writing to w. format "text" selects the text handler;
// anything else (including "") selects the JSON handler. level is parsed with
// ParseLevel.
func New(w io.Writer, level, format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: ParseLevel(level)}
	if strings.EqualFold(strings.TrimSpace(format), "text") {
		return slog.New(slog.NewTextHandler(w, opts))
	}
	return slog.New(slog.NewJSONHandler(w, opts))
}

// Discard returns a logger that drops all records.
func Discard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
