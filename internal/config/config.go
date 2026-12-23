package config

// Config stores runtime options for SparkX.
type Config struct {
	Port       int
	DeviceName string
	Debug      bool
	LogFormat  string
	NoTLS      bool
	// DiscoveryTimeoutSec controls how long peers stay visible without refresh.
	DiscoveryTimeoutSec int
	// ReceiveDir is where the server saves received files (web uploads). Empty = default ~/.sparkx/web-transfers.
	ReceiveDir string
	// PlainLoopback serves TLS to the network but also accepts plain HTTP from
	// this machine, for an embedded WebView that cannot trust our certificate.
	PlainLoopback bool
	// DeviceID is reported by /info, so devices added by address are recognised.
	DeviceID string
	// CertDir holds the TLS certificate. Empty = ~/.sparkx.
	CertDir string
}
