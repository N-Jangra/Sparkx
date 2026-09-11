package logging

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/estra/sparkx/internal/config"
)

func TestNewTextLogger(t *testing.T) {
	cfg := config.Config{LogFormat: "text", Debug: false}
	logger := New(cfg)
	if logger == nil {
		t.Fatal("New() returned nil")
	}
	ctx := context.Background()
	if !logger.Enabled(ctx, slog.LevelInfo) {
		t.Error("text logger should be enabled at INFO level")
	}
	if !logger.Enabled(ctx, slog.LevelWarn) {
		t.Error("text logger should be enabled at WARN level")
	}
	if !logger.Enabled(ctx, slog.LevelError) {
		t.Error("text logger should be enabled at ERROR level")
	}
}

func TestNewJSONLogger(t *testing.T) {
	cfg := config.Config{LogFormat: "json", Debug: false}
	logger := New(cfg)
	if logger == nil {
		t.Fatal("New() returned nil")
	}
	if !logger.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("json logger should be enabled at INFO level")
	}
}

func TestDebugMode(t *testing.T) {
	cfg := config.Config{LogFormat: "text", Debug: true}
	logger := New(cfg)
	if logger == nil {
		t.Fatal("New() returned nil")
	}
	if !logger.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("debug logger should be enabled at DEBUG level")
	}
}

func TestNonDebugHidesDebugLogs(t *testing.T) {
	cfg := config.Config{LogFormat: "text", Debug: false}
	logger := New(cfg)
	if logger.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("non-debug logger should NOT be enabled at DEBUG level")
	}
}

func TestLoggerOutputsText(t *testing.T) {
	var buf bytes.Buffer
	handler := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(handler)

	logger.Info("test message", "key", "value")
	output := buf.String()
	if output == "" {
		t.Error("expected log output, got empty string")
	}
	if !bytes.Contains(buf.Bytes(), []byte("test message")) {
		t.Errorf("output should contain 'test message', got: %s", output)
	}
	if !bytes.Contains(buf.Bytes(), []byte("key=value")) {
		t.Errorf("output should contain 'key=value', got: %s", output)
	}
}

func TestLoggerOutputsJSON(t *testing.T) {
	var buf bytes.Buffer
	handler := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(handler)

	logger.Info("json test", "count", 42)
	output := buf.String()
	if output == "" {
		t.Error("expected JSON log output, got empty string")
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"msg":"json test"`)) {
		t.Errorf("JSON output should contain message, got: %s", output)
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"count":42`)) {
		t.Errorf("JSON output should contain count field, got: %s", output)
	}
}

func TestDefaultFormatFallsBackToText(t *testing.T) {
	cfg := config.Config{LogFormat: "anything-else", Debug: false}
	logger := New(cfg)
	if logger == nil {
		t.Fatal("New() returned nil even with unknown format")
	}
}

func TestLogLevelsHierarchy(t *testing.T) {
	tests := []struct {
		debug   bool
		level   slog.Level
		enabled bool
	}{
		{false, slog.LevelDebug, false},
		{false, slog.LevelInfo, true},
		{false, slog.LevelWarn, true},
		{false, slog.LevelError, true},
		{true, slog.LevelDebug, true},
		{true, slog.LevelInfo, true},
		{true, slog.LevelWarn, true},
		{true, slog.LevelError, true},
	}
	for _, tt := range tests {
		cfg := config.Config{LogFormat: "text", Debug: tt.debug}
		logger := New(cfg)
		got := logger.Enabled(context.Background(), tt.level)
		if got != tt.enabled {
			t.Errorf("debug=%v level=%v: Enabled()=%v, want %v", tt.debug, tt.level, got, tt.enabled)
		}
	}
}
