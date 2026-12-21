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
	if err == nil || !strings.Contains(err.Error(), "DATABASE_PATH") {
		t.Fatalf("Validate = %v, want a DATABASE_PATH error for an empty environment", err)
	}
}

func TestLoadDevelopmentDefaults(t *testing.T) {
	t.Parallel()
	cfg := config.Load(devEnv(nil))

	if cfg.DatabasePath == "" {
		t.Error("DatabasePath default missing in development")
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
	if err == nil || !strings.Contains(err.Error(), "DATABASE_PATH") {
		t.Fatalf("Validate = %v, want a DATABASE_PATH error for bare production config", err)
	}

	cfg = config.Load(getenvFrom(productionEnv()))
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate with full config: %v, want nil", err)
	}
}

func TestValidateRejectsASpecialDatabasePath(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"data/app.db?mode=ro", ":memory:", "file:app.db"} {
		cfg := config.Load(devEnv(map[string]string{"DATABASE_PATH": path}))
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "DATABASE_PATH") {
			t.Errorf("DATABASE_PATH=%q: Validate = %v, want a DATABASE_PATH error", path, err)
		}
	}
}

func TestValidateRejectsTheDatabaseAsLogFile(t *testing.T) {
	t.Parallel()

	cfg := config.Load(devEnv(map[string]string{"DATABASE_PATH": "data/app.db", "LOG_FILE": "./data/app.db"}))
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "LOG_FILE") {
		t.Errorf("Validate = %v, want a LOG_FILE error", err)
	}
}

func productionEnv() map[string]string {
	return map[string]string{
		"ENVIRONMENT":   "production",
		"DATABASE_PATH": "/data/app.db",
	}
}
