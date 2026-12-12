package config_test

import (
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
)

func productionEnv() map[string]string { return nil }

func TestCoreDefaults(t *testing.T) {
	t.Parallel()
	cfg := config.Load(getenvFrom(nil))
	if cfg.Env != "production" || cfg.Addr() != "localhost:8080" {
		t.Errorf("defaults = %q, %q", cfg.Env, cfg.Addr())
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}
