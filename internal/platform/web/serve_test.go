package web_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/web"
)

// TestServeStopsWithAnOpenStream stops the server while an event stream
// runs. A deploy must not end with an error because a user reads an
// answer.
func TestServeStopsWithAnOpenStream(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	requestEnded := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(requestEnded)
		stream, err := web.NewEventStream(w)
		if err != nil {
			t.Error(err)
			return
		}
		_ = stream.Send("delta", "first")
		<-r.Context().Done()
	})
	var logs strings.Builder
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	go func() {
		served <- web.ServeWithGrace(ctx, ln, h, logging.New(&logs, slog.LevelInfo, logging.JSON), 20*time.Millisecond)
	}()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+ln.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	stop()
	if err := <-served; err != nil {
		t.Errorf("Serve = %v, want nil", err)
	}
	// The end of the connection also stops the work of the handler, for
	// example a model call.
	<-requestEnded
	if body, err := io.ReadAll(resp.Body); err == nil || !strings.Contains(string(body), "first") {
		t.Errorf("body = %q, err = %v, want the first event and a cut stream", body, err)
	}
	if !strings.Contains(logs.String(), `"msg":"server stopped"`) || strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("log = %s, want a normal stop", logs.String())
	}
}

func TestServeReturnsAListenerError(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := web.Serve(t.Context(), ln, http.NotFoundHandler(), slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("Serve returned nil for a closed listener")
	}
}
