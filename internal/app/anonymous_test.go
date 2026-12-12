package app

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// TestAnonymousRoutes leaves the repositories unset. These requests must
// finish before the first database call.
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
		{"GET", "/livez", "", http.StatusOK, ""},
		{"GET", "/login", "", http.StatusOK, ""},
		{"GET", "/static/style.css", "", http.StatusOK, ""},
		{"GET", "/me", "", http.StatusSeeOther, "/login"},
		{"GET", "/notes", "", http.StatusSeeOther, "/login"},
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
