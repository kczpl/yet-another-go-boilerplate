package app

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// Unset repositories make any unexpected database access fail the request.
func TestAnonymousRoutes(t *testing.T) {
	t.Parallel()
	cfg := config.Load(func(string) string { return "" })
	models, err := NewModels(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(slog.New(slog.DiscardHandler), cfg, repositories{}, models, metrics.New())
	for _, tt := range []struct {
		method, path, site string
		status             int
		location           string
	}{
		{"GET", "/", "", http.StatusSeeOther, "/login"},
		{"POST", "/logout", "", http.StatusSeeOther, "/login"},
		{"GET", "/missing", "", http.StatusNotFound, ""},
		{"GET", "/livez", "", http.StatusOK, ""},
		{"GET", "/login", "", http.StatusOK, ""},
		{"GET", "/static/style.css", "", http.StatusOK, ""},
		{"POST", "/login", "cross-site", http.StatusForbidden, ""},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, nil)
			if tt.site != "" {
				r.Header.Set("Sec-Fetch-Site", tt.site)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tt.status || w.Header().Get("Location") != tt.location {
				t.Errorf("status and location = %d, %q, want %d, %q", w.Code, w.Header().Get("Location"), tt.status, tt.location)
			}
		})
	}
}

func TestProtectedRoutesWithoutSession(t *testing.T) {
	t.Parallel()
	cfg := config.Load(func(string) string { return "" })
	reg := metrics.New()
	h := newHandler(slog.New(slog.DiscardHandler), cfg, repositories{}, Models{}, reg)

	for _, route := range []string{
		"GET /me", "POST /me",
		"GET /notes", "POST /notes", "POST /notes/{id}/delete",
		"GET /chat", "POST /chat",
		"GET /triage", "POST /triage",
	} {
		method, path, _ := strings.Cut(route, " ")
		path = strings.ReplaceAll(path, "{id}", "0192d365-1111-7abc-90ab-123456789abc")
		for _, tt := range []struct {
			name     string
			status   int
			redirect string
		}{
			{"browser", http.StatusSeeOther, "Location"},
			{"htmx", http.StatusUnauthorized, "HX-Redirect"},
		} {
			t.Run(route+"/"+tt.name, func(t *testing.T) {
				r := httptest.NewRequestWithContext(t.Context(), method, path, nil)
				if tt.name == "htmx" {
					r.Header.Set("HX-Request", "true")
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != tt.status {
					t.Errorf("status = %d, want %d", w.Code, tt.status)
				}
				if got := w.Header().Get(tt.redirect); got != "/login" {
					t.Errorf("%s = %q, want /login", tt.redirect, got)
				}
				if got := reg.Value("http_requests_total", route, strconv.Itoa(tt.status)); got != 1 {
					t.Errorf("request count for %s with status %d = %v, want 1", route, tt.status, got)
				}
			})
		}
	}
}

func TestReadiness(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		err    error
		status int
	}{
		{nil, http.StatusOK},
		{context.DeadlineExceeded, http.StatusServiceUnavailable},
	} {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			ping := func(ctx context.Context) error {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("readiness check has no deadline")
				}
				return tt.err
			}
			cfg := config.Load(func(string) string { return "" })
			h := newHandler(slog.New(slog.DiscardHandler), cfg, repositories{ping: ping}, Models{}, metrics.New())
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "GET", "/readyz", nil))
			if w.Code != tt.status {
				t.Errorf("response status = %d, want %d", w.Code, tt.status)
			}
		})
	}
}

func TestInvalidForm(t *testing.T) {
	t.Parallel()
	cfg := config.Load(func(string) string { return "" })
	h := newHandler(slog.New(slog.DiscardHandler), cfg, repositories{}, Models{}, metrics.New())
	for _, body := range []string{"email=%zz", "email=" + strings.Repeat("x", maxRequestBytes)} {
		r := httptest.NewRequestWithContext(t.Context(), "POST", "/login", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid form data") {
			t.Errorf("form of %d bytes: status = %d, want 400 with a safe message", len(body), w.Code)
		}
	}
}
