package config

import (
	"os"
	"strings"
	"testing"
)

// ─── Load defaults ──────────────────────────────────────────────────────────

func TestLoadDefaults(t *testing.T) {
	os.Clearenv()
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil) error: %v", err)
	}
	if cfg.Port != defaultPort {
		t.Errorf("Port = %d, want %d", cfg.Port, defaultPort)
	}
	if cfg.ChunkSize != defaultChunkSize {
		t.Errorf("ChunkSize = %d, want %d", cfg.ChunkSize, defaultChunkSize)
	}
	if cfg.LogFormat != defaultLogFormat {
		t.Errorf("LogFormat = %q, want %q", cfg.LogFormat, defaultLogFormat)
	}
	if cfg.Debug {
		t.Error("Debug should default to false")
	}
	if cfg.NoTLS {
		t.Error("NoTLS should default to false")
	}
	if cfg.DeviceName == "" {
		t.Error("DeviceName should not be empty by default")
	}
}

// ─── CLI flag overrides ─────────────────────────────────────────────────────

func TestLoadCLIFlags(t *testing.T) {
	os.Clearenv()
	args := []string{
		"--port", "9090",
		"--device-name", "TestBox",
		"--chunk-size", "4194304",
		"--debug",
		"--log-format", "json",
		"--no-tls",
	}
	cfg, err := Load(args)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Port != 9090 {
		t.Errorf("Port = %d, want 9090", cfg.Port)
	}
	if cfg.DeviceName != "TestBox" {
		t.Errorf("DeviceName = %q, want TestBox", cfg.DeviceName)
	}
	if cfg.ChunkSize != 4194304 {
		t.Errorf("ChunkSize = %d, want 4194304", cfg.ChunkSize)
	}
	if !cfg.Debug {
		t.Error("Debug should be true")
	}
	if cfg.LogFormat != "json" {
		t.Errorf("LogFormat = %q, want json", cfg.LogFormat)
	}
	if !cfg.NoTLS {
		t.Error("NoTLS should be true")
	}
}

// ─── Environment variable overrides ─────────────────────────────────────────

func TestLoadEnvVars(t *testing.T) {
	os.Clearenv()
	t.Setenv("SPARKX_PORT", "8080")
	t.Setenv("SPARKX_DEVICE_NAME", "EnvDevice")
	t.Setenv("SPARKX_CHUNK_SIZE", "1048576")
	t.Setenv("SPARKX_DEBUG", "true")
	t.Setenv("SPARKX_LOG_FORMAT", "json")

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.Port)
	}
	if cfg.DeviceName != "EnvDevice" {
		t.Errorf("DeviceName = %q, want EnvDevice", cfg.DeviceName)
	}
	if cfg.ChunkSize != 1048576 {
		t.Errorf("ChunkSize = %d, want 1048576", cfg.ChunkSize)
	}
	if !cfg.Debug {
		t.Error("Debug should be true from env")
	}
	if cfg.LogFormat != "json" {
		t.Errorf("LogFormat = %q, want json", cfg.LogFormat)
	}
}

func TestCLIOverridesEnv(t *testing.T) {
	os.Clearenv()
	t.Setenv("SPARKX_PORT", "8080")
	t.Setenv("SPARKX_DEVICE_NAME", "EnvName")

	cfg, err := Load([]string{"--port", "7070", "--device-name", "CLIName"})
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Port != 7070 {
		t.Errorf("Port = %d, want 7070 (CLI should override env)", cfg.Port)
	}
	if cfg.DeviceName != "CLIName" {
		t.Errorf("DeviceName = %q, want CLIName (CLI should override env)", cfg.DeviceName)
	}
}

func TestEnvInvalidValues(t *testing.T) {
	os.Clearenv()
	t.Setenv("SPARKX_PORT", "not-a-number")
	t.Setenv("SPARKX_DEBUG", "not-a-bool")
	t.Setenv("SPARKX_CHUNK_SIZE", "xyz")

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Port != defaultPort {
		t.Errorf("invalid env port should fall back to default, got %d", cfg.Port)
	}
	if cfg.Debug {
		t.Error("invalid env debug should fall back to false")
	}
	if cfg.ChunkSize != defaultChunkSize {
		t.Errorf("invalid env chunk size should fall back to default, got %d", cfg.ChunkSize)
	}
}

// ─── Validation ─────────────────────────────────────────────────────────────

func TestValidation(t *testing.T) {
	os.Clearenv()
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"port zero", []string{"--port", "0"}, "invalid port"},
		{"port negative", []string{"--port", "-1"}, "invalid port"},
		{"port too high", []string{"--port", "70000"}, "invalid port"},
		{"empty device name", []string{"--device-name", ""}, "device name must not be empty"},
		{"chunk size zero", []string{"--chunk-size", "0"}, "invalid chunk size"},
		{"chunk size negative", []string{"--chunk-size", "-100"}, "invalid chunk size"},
		{"bad log format", []string{"--log-format", "xml"}, "invalid log format"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(tt.args)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want to contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestValidPortBoundaries(t *testing.T) {
	os.Clearenv()
	for _, port := range []string{"1", "80", "443", "8080", "53317", "65535"} {
		_, err := Load([]string{"--port", port})
		if err != nil {
			t.Errorf("port %s should be valid, got error: %v", port, err)
		}
	}
}

func TestValidLogFormats(t *testing.T) {
	os.Clearenv()
	for _, fmt := range []string{"text", "json"} {
		_, err := Load([]string{"--log-format", fmt})
		if err != nil {
			t.Errorf("log format %q should be valid, got error: %v", fmt, err)
		}
	}
}

// ─── Invalid flags ──────────────────────────────────────────────────────────

func TestUnknownFlag(t *testing.T) {
	os.Clearenv()
	_, err := Load([]string{"--nonexistent-flag", "value"})
	if err == nil {
		t.Error("expected error for unknown flag")
	}
}

// ─── generateDeviceName ─────────────────────────────────────────────────────

func TestGenerateDeviceNameNotEmpty(t *testing.T) {
	for i := 0; i < 20; i++ {
		name := generateDeviceName()
		if name == "" {
			t.Fatal("generateDeviceName() returned empty string")
		}
	}
}

func TestGenerateDeviceNameFallback(t *testing.T) {
	hostname, _ := os.Hostname()
	name := generateDeviceName()
	if hostname != "" && hostname != "localhost" {
		if name != hostname {
			t.Errorf("expected hostname %q when available, got %q", hostname, name)
		}
	} else {
		if !strings.Contains(name, " ") {
			t.Errorf("fallback name should be 'Adjective Noun' format, got %q", name)
		}
	}
}

// ─── Config struct ──────────────────────────────────────────────────────────

func TestConfigStruct(t *testing.T) {
	cfg := Config{
		Port:       8080,
		DeviceName: "Test",
		ChunkSize:  1024,
		Debug:      true,
		LogFormat:  "json",
		NoTLS:      true,
	}
	if cfg.Port != 8080 {
		t.Error("struct field Port not set correctly")
	}
	if cfg.DeviceName != "Test" {
		t.Error("struct field DeviceName not set correctly")
	}
	if !cfg.Debug {
		t.Error("struct field Debug not set correctly")
	}
	if !cfg.NoTLS {
		t.Error("struct field NoTLS not set correctly")
	}
}
