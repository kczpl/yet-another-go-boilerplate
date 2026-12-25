package web_test

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/web"
)

func TestStaticRevalidatesWithAnETag(t *testing.T) {
	t.Parallel()
	h := web.Static()
	get := func(path, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	first := get("/static/style.css", "")
	etag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || first.Body.Len() == 0 || etag == "" {
		t.Fatalf("first request: status %d, %d bytes, ETag %q", first.Code, first.Body.Len(), etag)
	}
	if again := get("/static/style.css", etag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("second request: status %d, %d bytes, want 304 without a body", again.Code, again.Body.Len())
	}
	if stale := get("/static/style.css", `"old"`); stale.Code != http.StatusOK {
		t.Errorf("old ETag: status %d, want 200", stale.Code)
	}
	for _, path := range []string{"/static/", "/static/fonts/", "/static/missing.js"} {
		if rec := get(path, ""); rec.Code != http.StatusNotFound || rec.Header().Get("ETag") != "" {
			t.Errorf("%s: status %d, ETag %q, want 404 without an ETag", path, rec.Code, rec.Header().Get("ETag"))
		}
	}
}

func TestRenderSection(t *testing.T) {
	t.Parallel()
	page := template.Must(template.New("layout.html").Parse("page {{template \"section\" .}}{{define \"section\"}}{{.}}{{end}}"))
	for _, tt := range []struct {
		hx, want string
	}{
		{"", "page &lt;value&gt;"},
		{"true", "&lt;value&gt;"},
	} {
		for _, status := range []int{http.StatusOK, http.StatusUnprocessableEntity} {
			r := httptest.NewRequestWithContext(t.Context(), "POST", "/", nil)
			r.Header.Set("HX-Request", tt.hx)
			w := httptest.NewRecorder()
			if err := web.RenderSection(w, r, status, page, "section", "<value>"); err != nil {
				t.Fatal(err)
			}
			if w.Code != status || w.Body.String() != tt.want {
				t.Errorf("HX-Request %q: got %d %q, want %d %q", tt.hx, w.Code, w.Body, status, tt.want)
			}
		}
	}
}
