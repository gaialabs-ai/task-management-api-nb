// Package config loads service configuration from environment variables.
package config

import (
	"os"
	"strings"
)

// Default values and accepted settings.
const (
	DefaultPort     = "8080"
	DefaultLogLevel = "info"

	LogFormatJSON = "json"
	LogFormatText = "text"

	ginModeRelease = "release"
)

// Config holds runtime configuration for the service.
type Config struct {
	// Port is the TCP port the HTTP server listens on (PORT, default 8080).
	Port string
	// GinMode is the Gin mode (GIN_MODE): "debug", "release", "test" or "" (debug).
	GinMode string
	// LogLevel is one of debug, info, warn, error (LOG_LEVEL, default info).
	LogLevel string
	// LogFormat is json or text (LOG_FORMAT). Defaults to json when GIN_MODE=release,
	// otherwise text.
	LogFormat string
}

// Load reads configuration from the environment, applying defaults.
func Load() Config {
	cfg := Config{
		Port:      strings.TrimSpace(os.Getenv("PORT")),
		GinMode:   strings.TrimSpace(os.Getenv("GIN_MODE")),
		LogLevel:  strings.ToLower(strings.TrimSpace(os.Getenv("LOG_LEVEL"))),
		LogFormat: strings.ToLower(strings.TrimSpace(os.Getenv("LOG_FORMAT"))),
	}

	if cfg.Port == "" {
		cfg.Port = DefaultPort
	}

	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		cfg.LogLevel = DefaultLogLevel
	}

	switch cfg.LogFormat {
	case LogFormatJSON, LogFormatText:
	default:
		if cfg.GinMode == ginModeRelease {
			cfg.LogFormat = LogFormatJSON
		} else {
			cfg.LogFormat = LogFormatText
		}
	}

	return cfg
}
