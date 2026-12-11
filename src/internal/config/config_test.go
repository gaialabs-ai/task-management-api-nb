package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoadFromDefaults(t *testing.T) {
	cfg := LoadFrom(func(string) string { return "" })
	assert.Equal(t, Config{Port: "8080", GinMode: "", LogLevel: "info", LogFormat: "json"}, cfg)
}

func TestLoadFromOverrides(t *testing.T) {
	env := map[string]string{"PORT": "9090", "GIN_MODE": "release", "LOG_LEVEL": "debug", "LOG_FORMAT": "text"}
	cfg := LoadFrom(func(k string) string { return env[k] })
	assert.Equal(t, Config{Port: "9090", GinMode: "release", LogLevel: "debug", LogFormat: "text"}, cfg)
}

func TestLoadUsesProcessEnv(t *testing.T) {
	t.Setenv("PORT", "1234")
	assert.Equal(t, "1234", Load().Port)
}
