package config

import (
	"cmp"
	"errors"
)

// Config holds the common settings and the database location.
type Config struct {
	settings
	DatabaseURL string
}

// Load reads the settings from getenv. Only development has a default database.
func Load(getenv func(string) string) Config {
	cfg := Config{settings: loadSettings(getenv), DatabaseURL: getenv("DATABASE_URL")}
	if cfg.Development() {
		cfg.DatabaseURL = cmp.Or(cfg.DatabaseURL, "postgres://app:app@localhost:5432/app")
	}
	return cfg
}

// Validate checks the database location and the common settings.
func (c Config) Validate() error {
	errs := []error{c.settings.Validate()}
	if !c.Development() && c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required outside development (set ENVIRONMENT=development for local defaults)"))
	}
	return errors.Join(errs...)
}
