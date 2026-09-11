package config

// Config stores runtime options for SparkX.
type Config struct {
	Port       int
	DeviceName string
	ChunkSize  int
	Debug      bool
	LogFormat  string
	NoTLS      bool
	// DiscoveryTimeoutSec controls how long peers stay visible without refresh.
	DiscoveryTimeoutSec int
	// ReceiveDir is where the server saves received files (web uploads). Empty = default ~/.sparkx/web-transfers.
	ReceiveDir string
}
