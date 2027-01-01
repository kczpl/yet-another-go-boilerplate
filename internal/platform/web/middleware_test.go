package web_test

import (
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/web"
)

// TestRequestLogRecordsFirstFinalStatus checks a handler that writes a
// second status. The client gets only the first status, so the log must
// show the first status too.
func TestRequestLogRecordsFirstFinalStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		first func(http.ResponseWriter)
	}{
		{"explicit", func(w http.ResponseWriter) { w.WriteHeader(http.StatusCreated) }},
		{"implicit", func(w http.ResponseWriter) { _, _ = io.WriteString(w, "ok") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var logs strings.Builder
			logger := logging.New(&logs, slog.LevelInfo, logging.JSON)
			h := web.LogRequests(logger, web.NewHTTPMetrics(nil), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				tt.first(w)
				w.WriteHeader(http.StatusInternalServerError)
			}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			if strings.Contains(logs.String(), `"status":500`) {
				t.Fatal("log recorded a status that the client did not receive")
			}
		})
	}
}

func TestPanicUsesUnifiedResponse(t *testing.T) {
	t.Parallel()
	logger := logging.New(io.Discard, slog.LevelInfo, logging.JSON)
	panics := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("private cause") })
	h := web.RecoverPanics(logger, web.SecureHeaders(panics, false))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"status":500`) {
		t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "private cause") {
		t.Fatal("panic cause reached the client")
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("panic response lost security headers")
	}
}

func TestPanicAfterWriteAbortsResponse(t *testing.T) {
	t.Parallel()
	var logs strings.Builder
	logger := logging.New(&logs, slog.LevelInfo, logging.JSON)
	h := web.RecoverPanics(logger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "partial")
		panic("private cause")
	}))
	defer func() {
		if strings.Contains(logs.String(), "private cause") || !strings.Contains(logs.String(), `"error_type":`) {
			t.Errorf("log must classify the panic without its value: %s", logs.String())
		}
		if got := recover(); got != http.ErrAbortHandler {
			t.Errorf("panic = %v, want ErrAbortHandler", got)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	t.Fatal("partial response did not abort")
}

func TestTemplateFailureDoesNotCommitPartialHTML(t *testing.T) {
	t.Parallel()
	logger := logging.New(io.Discard, slog.LevelInfo, logging.JSON)
	tmpl := template.Must(template.New("fragment").Parse(`private prefix {{.Missing}}`))
	h := web.E(logger, func(w http.ResponseWriter, _ *http.Request) error {
		return web.RenderFragment(w, http.StatusOK, tmpl, "fragment", struct{}{})
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "private prefix") {
		t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSecureHeadersHSTS(t *testing.T) {
	t.Parallel()
	for _, hsts := range []bool{false, true} {
		rec := httptest.NewRecorder()
		web.SecureHeaders(http.NotFoundHandler(), hsts).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		got := rec.Header().Get("Strict-Transport-Security")
		if hsts && got != "max-age=31536000" {
			t.Errorf("HSTS = %q, want max-age=31536000", got)
		}
		if !hsts && got != "" {
			t.Errorf("HSTS = %q, want none in development", got)
		}
	}
}

func TestRequestLogSkipsProbes(t *testing.T) {
	t.Parallel()
	var logs strings.Builder
	logger := logging.New(&logs, slog.LevelInfo, logging.JSON)
	h := web.LogRequests(logger, web.NewHTTPMetrics(nil), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, path := range []string{"/livez", "/readyz", "/login"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Header().Get("X-Request-ID") == "" {
			t.Errorf("%s: no X-Request-ID header", path)
		}
	}
	if strings.Contains(logs.String(), "livez") || strings.Contains(logs.String(), "readyz") {
		t.Errorf("the request log contains a probe:\n%s", logs.String())
	}
	if strings.Count(logs.String(), "\n") != 1 || !strings.Contains(logs.String(), `"route":"unmatched"`) {
		t.Errorf("want only the application request, got %s", logs.String())
	}
}

// TestRequestLogHasTheSchema checks the keys of the request record that
// agents and the performance budgets read: the route pattern, the
// numeric duration, the body size, the queries, and the attrs that inner
// middleware adds. It also checks the request metrics.
func TestRequestLogHasTheSchema(t *testing.T) {
	t.Parallel()
	var logs strings.Builder
	logger := logging.New(&logs, slog.LevelInfo, logging.JSON)
	reg := metrics.New()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /notes/{id}", func(w http.ResponseWriter, r *http.Request) {
		logging.StatsFrom(r.Context()).AddQuery(2 * time.Millisecond)
		_ = logging.WithAttrs(r.Context(), slog.String("user_id", "user-1"))
		_, _ = io.WriteString(w, "hello")
	})
	h := web.LogRequests(logger, web.NewHTTPMetrics(reg), web.RecordRoute(mux))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/notes/42", nil))

	var line map[string]any
	if err := json.Unmarshal([]byte(logs.String()), &line); err != nil {
		t.Fatalf("parsing %q: %v", logs.String(), err)
	}
	want := map[string]any{
		"msg": "request", "method": "GET", "route": "GET /notes/{id}",
		"status": 200.0, "bytes": 5.0, "db_queries": 1.0, "db_ms": 2.0, "user_id": "user-1",
	}
	if _, ok := line["path"]; ok {
		t.Error("raw request path logged")
	}
	for k, v := range want {
		if line[k] != v {
			t.Errorf("%s = %v, want %v", k, line[k], v)
		}
	}
	if _, ok := line["duration_ms"].(float64); !ok {
		t.Errorf("duration_ms = %v, want a number", line["duration_ms"])
	}
	if _, ok := line["request_id"].(string); !ok {
		t.Error("the record has no request_id")
	}
	if got := reg.Value("http_requests_total", "GET /notes/{id}", "200"); got != 1 {
		t.Errorf("http_requests_total = %v, want 1", got)
	}
	if got := reg.Value("http_request_duration_seconds", "GET /notes/{id}"); got != 1 {
		t.Errorf("http_request_duration_seconds count = %v, want 1", got)
	}
}

func TestAbortedResponseKeepsRequestMetrics(t *testing.T) {
	t.Parallel()
	var logs strings.Builder
	logger := logging.New(&logs, slog.LevelInfo, logging.JSON)
	reg := metrics.New()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stream/{id}", func(w http.ResponseWriter, _ *http.Request) {
		if got := reg.Value("http_requests_in_flight"); got != 1 {
			t.Errorf("in flight = %v, want 1", got)
		}
		_, _ = io.WriteString(w, "partial")
		panic("stop")
	})
	h := web.LogRequests(logger, web.NewHTTPMetrics(reg), web.RecoverPanics(logger, web.RecordRoute(mux)))
	func() {
		defer func() {
			if got := recover(); got != http.ErrAbortHandler {
				t.Fatalf("panic = %v, want ErrAbortHandler", got)
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/stream/42", nil))
	}()
	if got := reg.Value("http_requests_in_flight"); got != 0 {
		t.Errorf("in flight after abort = %v, want 0", got)
	}
	if got := reg.Value("http_aborted_requests_total", "GET /stream/{id}"); got != 1 {
		t.Errorf("aborted = %v, want 1", got)
	}
	if got := reg.Value("http_requests_total", "GET /stream/{id}", "200"); got != 1 {
		t.Errorf("requests = %v, want 1 with the original status", got)
	}
	if !strings.Contains(logs.String(), `"aborted":true`) || !strings.Contains(logs.String(), `"bytes":7`) {
		t.Errorf("missing partial response summary in %s", logs.String())
	}
}

func TestRequestLogsOmitPrivateValues(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"error", "stream", "panic", "missing"} {
		t.Run(mode, func(t *testing.T) {
			var logs strings.Builder
			logger := logging.New(&logs, slog.LevelInfo, logging.JSON)
			mux := http.NewServeMux()
			mux.Handle("GET /notes/{id}", web.E(logger, func(w http.ResponseWriter, _ *http.Request) error {
				switch mode {
				case "stream":
					w.WriteHeader(http.StatusOK)
				case "panic":
					panic("private-panic")
				}
				return errors.New("private-cause")
			}))
			h := web.LogRequests(logger, web.NewHTTPMetrics(nil), web.RecoverPanics(logger, web.RecordRoute(mux)))
			path := "/notes/private-id?key=private-value"
			if mode == "missing" {
				path = "/private-missing"
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "GET", path, nil))
			out := logs.String()
			if strings.Contains(out, "private-") || strings.Contains(out, `"path":`) {
				t.Errorf("raw request data in logs: %s", out)
			}
			id := w.Header().Get("X-Request-ID")
			if id == "" || !strings.Contains(out, id) {
				t.Error("request correlation lost")
			}
			if mode != "missing" && (!strings.Contains(out, `"error_type":`) || strings.Count(out, id) != 2) {
				t.Errorf("expected a classified error and a correlated summary: %s", out)
			}
		})
	}
}
