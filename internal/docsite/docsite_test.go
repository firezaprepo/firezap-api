package docsite

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type spec struct {
	OpenAPI string                                `json:"openapi"`
	Info    struct{ Version string }              `json:"info"`
	Paths   map[string]map[string]json.RawMessage `json:"paths"`
}

type operation struct {
	Tags      []string                   `json:"tags"`
	Summary   string                     `json:"summary"`
	Auth      string                     `json:"x-auth"`
	Responses map[string]json.RawMessage `json:"responses"`
}

func loadSpec(t *testing.T) spec {
	t.Helper()
	data, err := fs.ReadFile(files, "openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var s spec
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("openapi.json is not valid JSON: %v", err)
	}
	return s
}

func TestSpecIsOpenAPI31(t *testing.T) {
	s := loadSpec(t)
	if !strings.HasPrefix(s.OpenAPI, "3.1.") {
		t.Fatalf("openapi = %q, want 3.1.x", s.OpenAPI)
	}
	if s.Info.Version == "" {
		t.Fatal("info.version is empty")
	}
}

// routePattern finds the routes registered in server.go: mux.HandleFunc("GET /path", …) and
// mux.Handle("GET /path", …).
var routePattern = regexp.MustCompile(`mux\.Handle(?:Func)?\("([A-Z]+) (/[^"]*)"`)

// TestEveryRouteIsDocumented keeps the reference in step with the router: a route added to
// server.go without its operation in openapi.json fails here.
func TestEveryRouteIsDocumented(t *testing.T) {
	src, err := os.ReadFile("../httpapi/server.go")
	if err != nil {
		t.Fatal(err)
	}
	s := loadSpec(t)
	matches := routePattern.FindAllStringSubmatch(string(src), -1)
	if len(matches) < 40 {
		t.Fatalf("found only %d routes in server.go: did the registration style change?", len(matches))
	}
	checked := 0
	for _, m := range matches {
		method, route := strings.ToLower(m[1]), m[2]
		if route == "/{$}" || strings.HasPrefix(route, "/dashboard") || strings.HasPrefix(route, "/docs") {
			continue
		}
		checked++
		ops, ok := s.Paths[route]
		if !ok {
			t.Errorf("%s %s is not in openapi.json paths", m[1], route)
			continue
		}
		if _, ok := ops[method]; !ok {
			t.Errorf("%s %s: path is documented but not this method", m[1], route)
		}
	}
	t.Logf("%d routes checked", checked)
}

var methods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true}

func TestEveryOperationIsComplete(t *testing.T) {
	s := loadSpec(t)
	auths := map[string]bool{"admin": true, "instance": true, "any": true, "none": true}
	for p, ops := range s.Paths {
		for m, raw := range ops {
			if !methods[m] {
				continue
			}
			var op operation
			if err := json.Unmarshal(raw, &op); err != nil {
				t.Errorf("%s %s: %v", m, p, err)
				continue
			}
			if len(op.Tags) == 0 || op.Summary == "" {
				t.Errorf("%s %s: needs a tag and a summary", m, p)
			}
			if !auths[op.Auth] {
				t.Errorf("%s %s: x-auth %q is not admin, instance, any or none", m, p, op.Auth)
			}
			ok2xx := false
			for code := range op.Responses {
				if strings.HasPrefix(code, "2") {
					ok2xx = true
				}
			}
			// GET /mcp exists only to say 405.
			if !ok2xx && !(p == "/mcp" && m == "get") {
				t.Errorf("%s %s: no 2xx response", m, p)
			}
		}
	}
}

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHandlerServesFiles(t *testing.T) {
	cases := []struct{ path, contentType, contains string }{
		{"/docs/", "text/html", "docs.js"},
		{"/docs/index.html", "text/html", "docs.js"},
		{"/docs/openapi.json", "application/json", `"openapi"`},
		{"/docs/docs.js", "text/javascript", "openapi.json"},
		{"/docs/docs.css", "text/css", ""},
		{"/docs/favicon.svg", "image/svg+xml", "<svg"},
		{"/docs/guides/en/01-overview.md", "text/markdown", "#"},
	}
	for _, c := range cases {
		rec := get(t, c.path)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d", c.path, rec.Code)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, c.contentType) {
			t.Errorf("%s: Content-Type %q, want %s", c.path, ct, c.contentType)
		}
		if !strings.Contains(rec.Body.String(), c.contains) {
			t.Errorf("%s: body does not contain %q", c.path, c.contains)
		}
		h := rec.Header()
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-cache" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") {
			t.Errorf("%s: missing security headers: %v", c.path, h)
		}
	}
}

func TestHandlerRefusesOtherPaths(t *testing.T) {
	for _, p := range []string{"/docs/missing.html", "/docs/../go.mod", "/docs/guides/", "/docs/guides/en", "/docs/docsite.go", "/other"} {
		if rec := get(t, p); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", p, rec.Code)
		}
	}
}

func guideNames(t *testing.T, lang string) []string {
	t.Helper()
	entries, err := fs.ReadDir(files, "guides/"+lang)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// TestGuidesInBothLanguages checks that every guide exists in English and Portuguese, is not
// empty, and is listed in docs.js (the page only shows the guides it lists).
func TestGuidesInBothLanguages(t *testing.T) {
	en, pt := guideNames(t, "en"), guideNames(t, "pt-BR")
	if len(en) < 10 {
		t.Fatalf("only %d English guides", len(en))
	}
	if strings.Join(en, ",") != strings.Join(pt, ",") {
		t.Fatalf("guides differ between languages:\nen:    %v\npt-BR: %v", en, pt)
	}
	js, err := fs.ReadFile(files, "docs.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range en {
		for _, lang := range []string{"en", "pt-BR"} {
			data, err := fs.ReadFile(files, "guides/"+lang+"/"+name)
			if err != nil || len(strings.TrimSpace(string(data))) < 200 {
				t.Errorf("guides/%s/%s is missing or too short", lang, name)
			}
		}
		if !strings.Contains(string(js), `"`+strings.TrimSuffix(name, ".md")+`"`) {
			t.Errorf("%s is not listed in docs.js", name)
		}
	}
}

// TestNoExternalResources keeps the page self-contained, like the dashboard.
func TestNoExternalResources(t *testing.T) {
	for _, name := range []string{"index.html", "docs.css", "docs.js"} {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"<script src=\"http", "<link href=\"http", "@import", "fonts.googleapis", "cdn."} {
			if strings.Contains(string(data), bad) {
				t.Errorf("%s contains %q", name, bad)
			}
		}
	}
}
