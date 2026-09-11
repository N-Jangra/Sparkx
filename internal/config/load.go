package config

import (
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
)

const (
	defaultPort      = 53317
	defaultChunkSize = 2 * 1024 * 1024
	defaultLogFormat = "text"
	defaultDiscoveryTimeoutSec = 30
)

var defaultDeviceAdjectives = []string{
	"Swift", "Bright", "Silent", "Cosmic", "Neon",
	"Turbo", "Mystic", "Solar", "Cyber", "Nova",
	"Lunar", "Pixel", "Storm", "Blaze", "Frost",
	"Zen", "Echo", "Dash", "Pulse", "Spark",
}
var defaultDeviceNouns = []string{
	"Station", "Hub", "Node", "Core", "Base",
	"Relay", "Tower", "Grid", "Link", "Port",
	"Vault", "Forge", "Nest", "Deck", "Dock",
	"Gate", "Lab", "Pod", "Den", "Arc",
}

func generateDeviceName() string {
	hostname, err := os.Hostname()
	if err == nil && hostname != "" && hostname != "localhost" {
		return hostname
	}
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	adj := defaultDeviceAdjectives[int(b[0])%len(defaultDeviceAdjectives)]
	noun := defaultDeviceNouns[int(b[1])%len(defaultDeviceNouns)]
	return adj + " " + noun
}

// Load parses config values from env vars and CLI flags.
// Flags override env-derived values.
func Load(args []string) (Config, error) {
	cfg := Config{
		Port:       intFromEnv("SPARKX_PORT", defaultPort),
		DeviceName: stringFromEnv("SPARKX_DEVICE_NAME", generateDeviceName()),
		ChunkSize:  intFromEnv("SPARKX_CHUNK_SIZE", defaultChunkSize),
		Debug:      boolFromEnv("SPARKX_DEBUG", false),
		LogFormat:  stringFromEnv("SPARKX_LOG_FORMAT", defaultLogFormat),
		DiscoveryTimeoutSec: intFromEnv("SPARKX_DISCOVERY_TIMEOUT", defaultDiscoveryTimeoutSec),
		ReceiveDir: stringFromEnv("SPARKX_RECEIVE_DIR", ""),
	}

	fs := flag.NewFlagSet("sparkx", flag.ContinueOnError)
	fs.IntVar(&cfg.Port, "port", cfg.Port, "server port")
	fs.StringVar(&cfg.DeviceName, "device-name", cfg.DeviceName, "device display name")
	fs.IntVar(&cfg.ChunkSize, "chunk-size", cfg.ChunkSize, "chunk size in bytes")
	fs.BoolVar(&cfg.Debug, "debug", cfg.Debug, "enable debug output")
	fs.StringVar(&cfg.LogFormat, "log-format", cfg.LogFormat, "log format: text|json")
	fs.BoolVar(&cfg.NoTLS, "no-tls", cfg.NoTLS, "disable TLS for max speed on trusted LANs")
	fs.IntVar(&cfg.DiscoveryTimeoutSec, "discovery-timeout", cfg.DiscoveryTimeoutSec, "peer discovery timeout in seconds")
	fs.StringVar(&cfg.ReceiveDir, "receive-dir", cfg.ReceiveDir, "directory where received files are saved (default: ~/.sparkx/web-transfers)")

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
	if cfg.DiscoveryTimeoutSec <= 0 {
		return fmt.Errorf("invalid discovery timeout %d: must be > 0", cfg.DiscoveryTimeoutSec)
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
