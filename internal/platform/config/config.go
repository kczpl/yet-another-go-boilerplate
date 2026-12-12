package config

import (
	"cmp"
	"errors"
	"strings"
)

// Config holds the common settings and the database location.
type Config struct {
	settings
	DatabasePath string
}

// Load reads the settings from getenv. Only development has a default database.
func Load(getenv func(string) string) Config {
	cfg := Config{settings: loadSettings(getenv), DatabasePath: getenv("DATABASE_PATH")}
	if cfg.Development() {
		cfg.DatabasePath = cmp.Or(cfg.DatabasePath, "data/app.db")
	}
	return cfg
}

// Validate checks the database location and the common settings.
func (c Config) Validate() error {
	errs := []error{c.settings.Validate()}
	if !c.Development() && c.DatabasePath == "" {
		errs = append(errs, errors.New("DATABASE_PATH is required outside development (set ENVIRONMENT=development for local defaults)"))
	}
	// The SQLite driver cuts its connection string at the first "?".
	// SQLite reads ":memory:" and a "file:" URI as special names, not as
	// a file: each connection of the pool then gets its own database.
	if p := c.DatabasePath; strings.Contains(p, "?") || p == ":memory:" || strings.HasPrefix(p, "file:") {
		errs = append(errs, errors.New(`DATABASE_PATH must be a plain file name without "?"`))
	}
	return errors.Join(errs...)
}
