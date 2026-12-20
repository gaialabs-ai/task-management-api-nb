// Package config reads and validates the server's environment configuration.
package config

import (
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"
)

const (
	defaultPort = "8080"
	defaultMode = gin.DebugMode
)

// Config is the validated server configuration.
type Config struct {
	Port    string
	GinMode string
}

// Load builds a Config from a lookup function (typically os.Getenv).
// PORT must be an integer in 1..65535 (default 8080); GIN_MODE must be
// debug, release or test (default debug).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{Port: defaultPort, GinMode: defaultMode}

	if p := getenv("PORT"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return Config{}, fmt.Errorf("invalid PORT %q: must be an integer between 1 and 65535", p)
		}
		cfg.Port = strconv.Itoa(n)
	}

	if m := getenv("GIN_MODE"); m != "" {
		switch m {
		case gin.DebugMode, gin.ReleaseMode, gin.TestMode:
			cfg.GinMode = m
		default:
			return Config{}, fmt.Errorf("invalid GIN_MODE %q: must be one of debug, release, test", m)
		}
	}

	return cfg, nil
}
