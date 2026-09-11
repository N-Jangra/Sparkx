package config

// Config stores runtime options for SparkX.
type Config struct {
	Port       int
	DeviceName string
	ChunkSize  int
	Debug      bool
	LogFormat  string
}
