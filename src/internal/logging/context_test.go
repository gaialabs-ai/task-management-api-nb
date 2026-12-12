package logging_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/logging"
	"github.com/stretchr/testify/assert"
)

func TestFromContext_FallsBackToDefault(t *testing.T) {
	assert.Same(t, slog.Default(), logging.FromContext(context.Background()))
	assert.Same(t, slog.Default(), logging.FromContext(logging.WithLogger(context.Background(), nil)))
}

func TestWithLogger_RoundTrip(t *testing.T) {
	var buf bytes.Buffer
	l := logging.NewLogger(&buf, logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON})
	ctx := logging.WithLogger(context.Background(), l)
	assert.Same(t, l, logging.FromContext(ctx))
}

func TestRequestID_RoundTrip(t *testing.T) {
	assert.Equal(t, "", logging.RequestID(context.Background()))
	ctx := logging.WithRequestID(context.Background(), "abc-123")
	assert.Equal(t, "abc-123", logging.RequestID(ctx))
}
