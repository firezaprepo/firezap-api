// Package docsite serves the API reference at /docs/: the OpenAPI document of every route, a
// page that renders it, and the guides in English and Portuguese. Like the dashboard, it is
// plain HTML, CSS and JavaScript embedded in the binary, with no build step and no requests to
// other sites.
package docsite

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed index.html docs.css docs.js favicon.svg openapi.json guides
var files embed.FS

// contentTypes are set by extension instead of asking the operating system, whose MIME table
// differs between machines (Windows may map .js to text/plain).
var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".svg":  "image/svg+xml",
	".md":   "text/markdown; charset=utf-8",
}

// securityHeaders lock the page down: only its own files, no inline scripts, no framing. The
// page reads its own files and nothing else; it never calls the API.
func securityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "+
		"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-cache")
}

// Handler serves the reference. Mount it as mux.Handle("GET /docs/", docsite.Handler()).
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		securityHeaders(w.Header())
		name := strings.TrimPrefix(r.URL.Path, "/docs/")
		if name == r.URL.Path || strings.Contains(name, "..") || strings.Contains(name, "\\") {
			http.NotFound(w, r)
			return
		}
		if name == "" {
			name = "index.html"
		}
		name = path.Clean(name)
		ct, known := contentTypes[path.Ext(name)]
		if !known {
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ct)
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	})
}
