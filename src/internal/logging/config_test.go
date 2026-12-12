package logging_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lookup(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

func TestConfigFromLookup(t *testing.T) {
	tests := []struct {
		name       string
		env        map[string]string
		wantLevel  slog.Level
		wantFormat string
	}{
		{"defaults are info and text outside production", map[string]string{}, slog.LevelInfo, logging.FormatText},
		{"release defaults to json", map[string]string{"GIN_MODE": "release"}, slog.LevelInfo, logging.FormatJSON},
		{"release is case insensitive", map[string]string{"GIN_MODE": "Release"}, slog.LevelInfo, logging.FormatJSON},
		{"debug gin mode defaults to text", map[string]string{"GIN_MODE": "debug"}, slog.LevelInfo, logging.FormatText},
		{"test gin mode defaults to text", map[string]string{"GIN_MODE": "test"}, slog.LevelInfo, logging.FormatText},
		{"explicit text wins in release", map[string]string{"GIN_MODE": "release", "LOG_FORMAT": "text"}, slog.LevelInfo, logging.FormatText},
		{"explicit json wins in dev", map[string]string{"LOG_FORMAT": "json"}, slog.LevelInfo, logging.FormatJSON},
		{"format is case and space insensitive", map[string]string{"LOG_FORMAT": " JSON "}, slog.LevelInfo, logging.FormatJSON},
		{"invalid format falls back to mode default (dev)", map[string]string{"LOG_FORMAT": "xml"}, slog.LevelInfo, logging.FormatText},
		{"invalid format falls back to mode default (release)", map[string]string{"LOG_FORMAT": "xml", "GIN_MODE": "release"}, slog.LevelInfo, logging.FormatJSON},
		{"debug level", map[string]string{"LOG_LEVEL": "debug"}, slog.LevelDebug, logging.FormatText},
		{"info level", map[string]string{"LOG_LEVEL": "info"}, slog.LevelInfo, logging.FormatText},
		{"warn level", map[string]string{"LOG_LEVEL": "warn"}, slog.LevelWarn, logging.FormatText},
		{"warning alias", map[string]string{"LOG_LEVEL": "warning"}, slog.LevelWarn, logging.FormatText},
		{"error level", map[string]string{"LOG_LEVEL": "error"}, slog.LevelError, logging.FormatText},
		{"level is case and space insensitive", map[string]string{"LOG_LEVEL": "  DeBuG "}, slog.LevelDebug, logging.FormatText},
		{"invalid level falls back to info", map[string]string{"LOG_LEVEL": "verbose"}, slog.LevelInfo, logging.FormatText},
		{"empty level falls back to info", map[string]string{"LOG_LEVEL": ""}, slog.LevelInfo, logging.FormatText},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := logging.ConfigFromLookup(lookup(tc.env))
			assert.Equal(t, tc.wantLevel, cfg.Level)
			assert.Equal(t, tc.wantFormat, cfg.Format)
		})
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("LOG_LEVEL", "error")
	t.Setenv("LOG_FORMAT", "json")
	t.Setenv("GIN_MODE", "debug")
	cfg := logging.ConfigFromEnv()
	assert.Equal(t, slog.LevelError, cfg.Level)
	assert.Equal(t, logging.FormatJSON, cfg.Format)
}

func TestNewLogger_Formats(t *testing.T) {
	var jsonBuf, textBuf bytes.Buffer
	logging.NewLogger(&jsonBuf, logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}).Info("hello", "k", "v")
	logging.NewLogger(&textBuf, logging.Config{Level: slog.LevelInfo, Format: logging.FormatText}).Info("hello", "k", "v")

	assert.True(t, strings.HasPrefix(jsonBuf.String(), "{"), jsonBuf.String())
	assert.Contains(t, jsonBuf.String(), `"msg":"hello"`)
	assert.False(t, strings.HasPrefix(textBuf.String(), "{"), textBuf.String())
	assert.Contains(t, textBuf.String(), "msg=hello")
}

func TestNewLogger_LevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	l := logging.NewLogger(&buf, logging.Config{Level: slog.LevelWarn, Format: logging.FormatJSON})
	l.Debug("d")
	l.Info("i")
	l.Warn("w")
	l.Error("e")
	out := buf.String()
	assert.NotContains(t, out, `"msg":"d"`)
	assert.NotContains(t, out, `"msg":"i"`)
	assert.Contains(t, out, `"msg":"w"`)
	assert.Contains(t, out, `"msg":"e"`)
}

func TestSetup_InstallsDefault(t *testing.T) {
	orig := slog.Default()
	t.Cleanup(func() { slog.SetDefault(orig) })
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FORMAT", "json")

	l := logging.Setup()
	require.NotNil(t, l)
	assert.Same(t, l, slog.Default())
	assert.True(t, l.Enabled(context.Background(), slog.LevelDebug))
}
