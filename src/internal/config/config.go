// Package config loads service configuration from environment variables.
package config

import "os"

// Config holds runtime configuration for the REST server.
type Config struct {
	Port      string
	GinMode   string
	LogLevel  string
	LogFormat string
}

// Load reads configuration from the process environment.
func Load() Config {
	return LoadFrom(os.Getenv)
}

// LoadFrom reads configuration using the supplied getenv function.
func LoadFrom(getenv func(string) string) Config {
	return Config{
		Port:      get(getenv, "PORT", "8080"),
		GinMode:   get(getenv, "GIN_MODE", ""),
		LogLevel:  get(getenv, "LOG_LEVEL", "info"),
		LogFormat: get(getenv, "LOG_FORMAT", "json"),
	}
}

func get(getenv func(string) string, key, def string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return def
}
