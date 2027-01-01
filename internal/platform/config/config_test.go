package config_test

import (
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
)

func TestLoadDefaultsToProduction(t *testing.T) {
	t.Parallel()
	cfg := config.Load(getenvFrom(nil))

	if cfg.Env != "production" {
		t.Errorf("Env = %q, want production — a missing ENVIRONMENT must fail closed", cfg.Env)
	}
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("Validate = %v, want a DATABASE_URL error for an empty environment", err)
	}
}

func TestLoadDevelopmentDefaults(t *testing.T) {
	t.Parallel()
	cfg := config.Load(devEnv(nil))

	if cfg.DatabaseURL == "" {
		t.Error("DatabaseURL default missing in development")
	}
	if cfg.Addr() != "localhost:8080" {
		t.Errorf("Addr = %q, want localhost:8080", cfg.Addr())
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate: %v, want nil — development runs on defaults", err)
	}
}

func TestValidateProductionRequiresExplicitConfig(t *testing.T) {
	t.Parallel()

	cfg := config.Load(getenvFrom(map[string]string{"ENVIRONMENT": "production"}))
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("Validate = %v, want a DATABASE_URL error for bare production config", err)
	}

	cfg = config.Load(getenvFrom(productionEnv()))
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate with full config: %v, want nil", err)
	}
}

func productionEnv() map[string]string {
	return map[string]string{
		"ENVIRONMENT":  "production",
		"DATABASE_URL": "postgres://user:pass@db:5432/app",
	}
}

func TestMigrationMode(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", "check", "auto", "skip"} {
		cfg := config.Load(devEnv(map[string]string{"MIGRATION_MODE": mode}))
		if mode == "" && cfg.MigrationMode != "auto" {
			t.Error("empty mode must retain automatic migrations")
		}
		if (cfg.Validate() != nil) != (mode == "skip") {
			t.Errorf("mode %q: %v", mode, cfg.Validate())
		}
	}
}
