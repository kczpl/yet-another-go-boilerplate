// Package web provides the HTML layout, static files and HTTP middleware.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed layout.html
var layoutFS embed.FS

//go:embed static
var staticFS embed.FS

// Page holds the fields that the shared layout needs.
type Page struct {
	Title    string
	LoggedIn bool
}

// MustPage parses the layout and one page in isolation.
// Call it at startup so an invalid template fails immediately.
func MustPage(feature fs.FS, page string) *template.Template {
	t := template.Must(template.ParseFS(layoutFS, "layout.html"))
	return template.Must(t.ParseFS(feature, page))
}

// ParseForm maps malformed and oversized forms to a safe HTTP 400 response.
func ParseForm(r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return BadRequest("invalid form data")
	}
	return nil
}

// RenderSection sends the named section to htmx and the full page to other clients.
func RenderSection(w http.ResponseWriter, r *http.Request, status int, t *template.Template, name string, data any) error {
	if IsHTMX(r) {
		return RenderFragment(w, status, t, name, data)
	}
	return RenderPage(w, status, t, data)
}

// RenderPage renders the full layout with the page content.
func RenderPage(w http.ResponseWriter, status int, t *template.Template, data any) error {
	return render(w, status, t, "layout.html", data)
}

// RenderFragment renders a named template without the layout.
func RenderFragment(w http.ResponseWriter, status int, t *template.Template, name string, data any) error {
	return render(w, status, t, name, data)
}

// Buffer the page so a template error can still return HTTP 500.
func render(w http.ResponseWriter, status int, t *template.Template, name string, data any) error {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		return fmt.Errorf("rendering template %s: %w", name, err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
	return nil
}

// IsHTMX reports whether htmx sent the request.
func IsHTMX(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

// Static serves the embedded assets. Browsers must check each asset again
// because the URLs do not contain a version. The ETag makes the check
// cheap: an asset that did not change gets a 304 without a body. An
// embedded file has no modification time, so there is no other validator.
func Static() http.Handler {
	etag := staticETag()
	files := http.FileServerFS(staticFS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The file server lists the files of a directory.
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, no-cache")
		w.Header().Set("ETag", etag)
		files.ServeHTTP(w, r)
	})
}

// staticETag returns one ETag for all assets: a hash of their content. A
// release that changes one asset makes a browser load all of them again.
func staticETag() string {
	hash := sha256.New()
	err := fs.WalkDir(staticFS, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := staticFS.ReadFile(path)
		hash.Write(data)
		return err
	})
	if err != nil {
		panic(fmt.Sprintf("web: reading the embedded assets: %v", err))
	}
	return `"` + hex.EncodeToString(hash.Sum(nil)[:16]) + `"`
}
