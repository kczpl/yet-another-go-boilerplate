package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

func TestDebugHandler(t *testing.T) {
	t.Parallel()
	h := debugHandler(metrics.New())
	for _, path := range []string{
		"/metrics",
		"/debug/pprof/",
		"/debug/pprof/goroutine?debug=1",
		"/debug/pprof/cmdline",
		"/debug/vars",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(rec.Body.String(), "go_goroutines ") {
		t.Errorf("/metrics has no runtime metrics:\n%s", rec.Body.String())
	}
}

func TestStartDebugServerFailsFast(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)
	srv, err := startDebugServer("127.0.0.1:0", http.NotFoundHandler(), logger)
	if err != nil {
		t.Fatalf("start on a free port: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	// A bad address must fail at startup, not later in the background.
	if _, err := startDebugServer("256.0.0.1:0", http.NotFoundHandler(), logger); err == nil {
		t.Fatal("started on a bad address")
	}
}
