package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
)

const (
	defaultPort      = 53317
	defaultChunkSize = 2 * 1024 * 1024
	defaultDevice    = "sparkx"
	defaultLogFormat = "text"
)

// Load parses config values from env vars and CLI flags.
// Flags override env-derived values.
func Load(args []string) (Config, error) {
	cfg := Config{
		Port:       intFromEnv("SPARKX_PORT", defaultPort),
		DeviceName: stringFromEnv("SPARKX_DEVICE_NAME", defaultDevice),
		ChunkSize:  intFromEnv("SPARKX_CHUNK_SIZE", defaultChunkSize),
		Debug:      boolFromEnv("SPARKX_DEBUG", false),
		LogFormat:  stringFromEnv("SPARKX_LOG_FORMAT", defaultLogFormat),
	}

	fs := flag.NewFlagSet("sparkx", flag.ContinueOnError)
	fs.IntVar(&cfg.Port, "port", cfg.Port, "server port")
	fs.StringVar(&cfg.DeviceName, "device-name", cfg.DeviceName, "device display name")
	fs.IntVar(&cfg.ChunkSize, "chunk-size", cfg.ChunkSize, "chunk size in bytes")
	fs.BoolVar(&cfg.Debug, "debug", cfg.Debug, "enable debug output")
	fs.StringVar(&cfg.LogFormat, "log-format", cfg.LogFormat, "log format: text|json")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if err := validate(cfg); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func validate(cfg Config) error {
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("invalid port %d: must be between 1 and 65535", cfg.Port)
	}
	if cfg.DeviceName == "" {
		return errors.New("device name must not be empty")
	}
	if cfg.ChunkSize <= 0 {
		return fmt.Errorf("invalid chunk size %d: must be > 0", cfg.ChunkSize)
	}
	if cfg.LogFormat != "text" && cfg.LogFormat != "json" {
		return fmt.Errorf("invalid log format %q: must be text or json", cfg.LogFormat)
	}
	return nil
}

func intFromEnv(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func boolFromEnv(key string, fallback bool) bool {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return b
}

func stringFromEnv(key, fallback string) string {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	return raw
}
