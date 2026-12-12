package config

// Config holds the common settings of one process.
type Config struct{ settings }

// Load reads the common settings from getenv.
func Load(getenv func(string) string) Config {
	return Config{settings: loadSettings(getenv)}
}
