package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupKeepsExistingFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("CUSTOM=value"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := setup(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(".env"); err != nil || string(data) != "CUSTOM=value" {
		t.Fatal("setup changed an existing configuration")
	}
}

func TestWorktreeReservations(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("API_PORT=8090\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	here := t.TempDir()
	got, err := settingsFor("PORT=8080\nAPI_PORT=8080\nPOSTGRES_PORT=5432\nPOSTGRES_TEST_PORT=5433\nDATABASE_URL=postgres://localhost:5432/app\n", here, []string{dir, here})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "PORT=8090") || strings.Contains(got, "localhost:5432/") || !strings.Contains(got, "COMPOSE_PROJECT_NAME=dev-") || !strings.Contains(got, "WORKER_DEBUG_ADDR=") {
		t.Fatal("expected a separate port set and compose project")
	}
}

func TestOccupiedPort(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if available([]int{l.Addr().(*net.TCPAddr).Port}, nil) {
		t.Error("selected a port already in use")
	}
}
