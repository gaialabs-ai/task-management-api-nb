// Package config loads and validates process configuration from environment
// variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Environment variable names.
const (
	EnvPort              = "PORT"
	EnvGinMode           = "GIN_MODE"
	EnvCORSAllowedOrigin = "CORS_ALLOWED_ORIGIN"
)

// Defaults applied when a variable is unset or empty.
const (
	DefaultPort = 8080
	// DefaultGinMode is release: the server no longer forces debug mode.
	DefaultGinMode = "release"
	// DefaultCORSOrigin keeps the historical behaviour of allowing any origin.
	DefaultCORSOrigin = "*"
)

// Config holds validated settings.
type Config struct {
	Port              int
	GinMode           string
	CORSAllowedOrigin string
}

// Addr returns the listen address, e.g. ":8080".
func (c Config) Addr() string { return ":" + strconv.Itoa(c.Port) }

// Load reads configuration from the process environment.
func Load() (Config, error) {
	return FromLookup(os.LookupEnv)
}

// FromLookup builds a Config using the given lookup function (os.LookupEnv
// signature). All problems are reported together.
func FromLookup(lookup func(string) (string, bool)) (Config, error) {
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}

	cfg := Config{Port: DefaultPort, GinMode: DefaultGinMode, CORSAllowedOrigin: DefaultCORSOrigin}
	var errs []error

	if v := get(EnvPort); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			errs = append(errs, fmt.Errorf("%s must be an integer between 1 and 65535, got %q", EnvPort, v))
		} else {
			cfg.Port = p
		}
	}

	if v := get(EnvGinMode); v != "" {
		switch v {
		case "debug", "release", "test":
			cfg.GinMode = v
		default:
			errs = append(errs, fmt.Errorf("%s must be one of debug, release, test, got %q", EnvGinMode, v))
		}
	}

	if v := get(EnvCORSAllowedOrigin); v != "" {
		if err := validateOrigin(v); err != nil {
			errs = append(errs, fmt.Errorf("%s %w", EnvCORSAllowedOrigin, err))
		} else {
			cfg.CORSAllowedOrigin = v
		}
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

// validateOrigin accepts "*" or a bare origin such as https://example.com[:port].
func validateOrigin(v string) error {
	if v == "*" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("must be \"*\" or an origin like https://example.com, got %q", v)
	}
	return nil
}
