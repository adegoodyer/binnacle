package http

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/adegoodyer/binnacle/internal/live"
	"github.com/adegoodyer/binnacle/internal/version"
	"github.com/adegoodyer/binnacle/web"
)

func newServer(t *testing.T) (*Server, *bytes.Buffer) {
	t.Helper()
	return newServerWith(t, "../dashboard/testdata/good/binnacle.yaml")
}

func newServerWith(t *testing.T, config string) (*Server, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	dash, err := live.Open(config, log)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Version: version.Info{Release: "v0.0.0-test", Commit: "1a2b3c4d"}, Log: log, Config: dash, Web: testWeb(t)})
	if err != nil {
		t.Fatal(err)
	}
	return s, &logs
}

func get(t *testing.T, s *Server, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

// UAT 0.9 (the app's half): the App Factory endpoints.
func TestEndpoints(t *testing.T) {
	s, _ := newServer(t)
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/healthz", "ok", 200},
		{"/readyz", "ok", 200},
		{"/", "Example Lab", 200},
		{"/static/dist/app.test.css", "body{}", 200},
		{"/settings", "Text size", 200},
		{"/static/dist/manifest.json", "", 404},
		{"/static/dist/", "", 404},
		{"/robots.txt", "Disallow: /", 200},
		{"/nope", "", 404},
	} {
		w := get(t, s, tc.path)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.body) {
			t.Errorf("%s: %d %q", tc.path, w.Code, w.Body.String())
		}
	}
}

func TestVersion(t *testing.T) {
	s, _ := newServer(t)
	for _, path := range []string{"/version", "/version.json"} {
		testVersionAt(t, s, path)
	}
}

func testVersionAt(t *testing.T, s *Server, path string) {
	t.Helper()
	w := get(t, s, path)
	var v version.Info
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Release != "v0.0.0-test" || v.Commit != "1a2b3c4d" {
		t.Fatalf("%s: %q, %v", path, w.Body.String(), err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("%s must not be cached", path)
	}
}

func TestReadyzDuringShutdown(t *testing.T) {
	s, _ := newServer(t)
	s.ShutDown()
	if w := get(t, s, "/readyz"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("readyz while shutting down: %d", w.Code)
	}
	// liveness stays up - the pod is finishing its requests, not broken
	if w := get(t, s, "/healthz"); w.Code != http.StatusOK {
		t.Errorf("healthz while shutting down: %d", w.Code)
	}
}

func TestMetrics(t *testing.T) {
	s, _ := newServer(t)
	get(t, s, "/healthz")
	body := get(t, s, "/metrics").Body.String()
	for _, want := range []string{
		`binnacle_build_info{commit="1a2b3c4d",version="v0.0.0-test"} 1`,
		`binnacle_http_requests_total{code="200",method="GET",route="GET /healthz"} 1`,
		`go_goroutines`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %s", want)
		}
	}
}

// UAT X.2: the security headers are on every response: each page and address, a file, a redirect and every refusal.
func TestSecurityHeaders(t *testing.T) {
	s, _ := newServerWith(t, "../../examples/config/binnacle.yaml")
	for path, code := range map[string]int{
		"/": 200, "/settings": 200, "/licences": 200, "/privacy": 200, "/offline": 200, "/status?ids=ledger": 200,
		"/sw.js": 200, "/manifest.webmanifest": 200, "/robots.txt": 200, "/static/dist/app.test.css": 200, "/icons/ledger.svg": 200,
		"/healthz": 200, "/readyz": 200, "/version": 200, "/version.json": 200, "/metrics": 200,
		"/nope": 404, "/static/nope.js": 404, "/icons/nope.svg": 404, "//settings": 307,
		"POST /": 405, "POST /search": 415,
	} {
		method, target, ok := strings.Cut(path, " ")
		if !ok {
			method, target = http.MethodGet, path
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/", nil)
		r.URL.Path, r.URL.RawQuery, _ = strings.Cut(target, "?")
		s.Handler().ServeHTTP(w, r)
		if w.Code != code {
			t.Errorf("%s: %d, want %d", path, w.Code, code)
		}
		h := w.Header()
		for k, want := range map[string]string{
			"X-Frame-Options":        "DENY",
			"X-Content-Type-Options": "nosniff",
			"Referrer-Policy":        "strict-origin-when-cross-origin",
			"X-Robots-Tag":           "noindex",
		} {
			if h.Get(k) != want {
				t.Errorf("%s: %s = %q, want %q", path, k, h.Get(k), want)
			}
		}
		// an icon has a stricter policy of its own
		if csp := h.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'self'") && !strings.Contains(csp, "sandbox") {
			t.Errorf("%s: CSP %q", path, h.Get("Content-Security-Policy"))
		}
	}
}

// UAT X.1: every inline script in every template is allowed by its hash in the CSP header.
func TestEveryInlineScriptIsInTheCSP(t *testing.T) {
	s, _ := newServer(t)
	csp := get(t, s, "/").Header().Get("Content-Security-Policy")
	n := 0
	err := fs.WalkDir(web.FS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := fs.ReadFile(web.FS, path)
		for _, script := range inlineScripts(string(b)) {
			n++
			if !strings.Contains(csp, cspHash(script)) {
				t.Errorf("%s: an inline script is missing from the CSP", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no inline scripts found - the theme script should be one")
	}
}

func TestTemplateActionInInlineScriptIsRefused(t *testing.T) {
	fsys := fstest.MapFS{"templates/bad.html": {Data: []byte(`<script>var x = "{{.X}}";</script>`)}}
	if _, err := scriptHashes(fsys, "templates"); err == nil {
		t.Fatal("want an error for a template action inside an inline script")
	}
}

// UAT X.3: the log holds the route, never the path's query or the client's address.
func TestLogsHoldNothingPersonal(t *testing.T) {
	s, logs := newServer(t)
	r := httptest.NewRequest(http.MethodGet, "/?q=my-secret-search", nil)
	r.RemoteAddr = "192.0.2.7:51234"
	s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	out := logs.String()
	if !strings.Contains(out, `"route":"GET /{$}"`) {
		t.Errorf("log lacks the route: %s", out)
	}
	for _, leak := range []string{"my-secret-search", "192.0.2.7", "q="} {
		if strings.Contains(out, leak) {
			t.Errorf("log holds %q: %s", leak, out)
		}
	}
}

// UAT X.3: a whole session, with something private in every place a visitor or the config can put it, leaves none of
// it in the log.
func TestSessionLogsNothingPrivate(t *testing.T) {
	const private = "zz-private"
	s, logs := newServer(t)
	for _, target := range []string{
		"/?tag=" + private, "/?status=" + private, "/status?ids=" + private, "/settings?" + private, "/" + private,
		"/static/" + private, "/icons/" + private + ".svg", "/licences#" + private,
	} {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.Header.Set("User-Agent", private)
		r.Header.Set("Referer", "https://"+private+".example.internal/")
		r.Header.Set("Cookie", "session="+private)
		r.Header.Set("X-Forwarded-For", private)
		s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	}
	for _, body := range []string{
		`{"q":"` + private + `","usage":{"` + private + `":{"score":1,"last":1}}}`, `{"q":"` + private, `{"q":"` + strings.Repeat(private, 9000) + `"}`,
	} {
		r := httptest.NewRequest(http.MethodPost, "/search", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	}
	out := logs.String()
	if strings.Count(out, `"msg":"request"`) != 11 {
		t.Errorf("want 11 requests logged: %s", out)
	}
	if strings.Contains(out, private) {
		t.Errorf("the log holds something private: %s", out)
	}
}

// A request the client abandons is counted as 499 and logged as information, not an error.
func TestAbandonedRequest(t *testing.T) {
	s, logs := newServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
	if !strings.Contains(logs.String(), `"status":499`) || strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("want a 499 at info: %s", logs.String())
	}
}

// UAT 1.11 (the app's half): a config that stops loading shows the banner with the first problem, keeps the last
// good dashboard and sets binnacle_config_valid to 0
func TestBannerWhenTheConfigStopsLoading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binnacle.yaml")
	if err := os.WriteFile(path, []byte("title: Example Lab\nfooter: \"© 2026 Example\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := newServerWith(t, path)
	body := get(t, s, "/").Body.String()
	if strings.Contains(body, "Config not loaded") || !strings.Contains(body, "© 2026 Example") || !strings.Contains(body, "config loaded") {
		t.Fatalf("before: %s", body)
	}
	if err := os.WriteFile(path, []byte("title: Example Lab\ntheme: dark\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.opts.Config.(*live.Config).Reload()
	body = get(t, s, "/").Body.String()
	if !strings.Contains(body, "Config not loaded") || !strings.Contains(body, "binnacle.yaml:2") || !strings.Contains(body, "Example Lab") {
		t.Fatalf("after: %s", body)
	}
	// the page names the file, never the folder the server keeps it in
	if strings.Contains(body, filepath.Dir(path)) {
		t.Error("the banner shows the config's folder")
	}
	if m := get(t, s, "/metrics").Body.String(); !strings.Contains(m, "binnacle_config_valid 0") {
		t.Error("binnacle_config_valid should be 0")
	}
}

// testWeb is web.FS with a stand-in build, so the tests need neither cmd/build nor its Tailwind download
func testWeb(t *testing.T) fs.FS {
	t.Helper()
	m := fstest.MapFS{}
	err := fs.WalkDir(web.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(p, "static/dist/") {
			return err
		}
		b, err := fs.ReadFile(web.FS, p)
		m[p] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	m["static/dist/manifest.json"] = &fstest.MapFile{Data: []byte(`{"app.css": "app.test.css", "app.js": "app.test.js", "sw.js": "sw.test.js"}`)}
	m["static/dist/sw.test.js"] = &fstest.MapFile{Data: []byte("/* the worker */")}
	m["static/dist/app.test.css"] = &fstest.MapFile{Data: []byte("body{}")}
	m["static/dist/app.test.js"] = &fstest.MapFile{Data: []byte("void 0")}
	return m
}

// the fingerprinted build is cached for a year, fonts for a week, pages never without revalidating
func TestCaching(t *testing.T) {
	s, _ := newServer(t)
	for path, want := range map[string]string{
		"/static/dist/app.test.css":                  "public, max-age=31536000, immutable",
		"/static/fonts/geist-latin-400-normal.woff2": "public, max-age=604800",
		"/":         "no-cache",
		"/settings": "no-cache",
	} {
		w := get(t, s, path)
		if w.Code != 200 || w.Header().Get("Cache-Control") != want {
			t.Errorf("%s: %d %q, want %q", path, w.Code, w.Header().Get("Cache-Control"), want)
		}
	}
}

// the page links the fingerprinted build, and a missing manifest stops the start with a clear message
func TestAssets(t *testing.T) {
	s, _ := newServer(t)
	body := get(t, s, "/").Body.String()
	for _, want := range []string{`href="/static/dist/app.test.css"`, `src="/static/dist/app.test.js"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	empty := fstest.MapFS{"templates/layout.html": &fstest.MapFile{Data: []byte(`{{define "layout"}}{{end}}`)}}
	dash, err := live.Open("../dashboard/testdata/good/binnacle.yaml", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Config: dash, Web: empty}); err == nil || !strings.Contains(err.Error(), "task build") {
		t.Fatalf("want a missing-build error, got %v", err)
	}
}

// UAT 1.28 (the page's half): the Settings page has every control, each saying which value it sets
func TestSettingsPage(t *testing.T) {
	s, _ := newServer(t)
	body := get(t, s, "/settings").Body.String()
	for _, want := range []string{
		`data-setting="theme" data-value="dark"`, `data-setting="size" data-value="xl"`,
		`data-setting="font" data-value="hyperlegible"`, `data-setting="links" data-value="same"`,
		`data-action="reset"`, `data-action="clear-usage"`, `id="usage-cleared" role="status"`, "v0.0.0-test", "1a2b3c4d",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("settings lacks %s", want)
		}
	}
}

// UAT 1.27: icons are served by binnacle itself - the built-in ones cached for a week, icons_dir's revalidated - and
// an icon opened on its own can't run anything. Only a file the config loaded from icons_dir is reachable.
func TestIcons(t *testing.T) {
	s, _ := newServer(t)
	for path, cache := range map[string]string{
		"/static/icons/argo-cd.svg": "public, max-age=604800",
		"/icons/ledger.svg":         "no-cache",
		"/icons/ledger-light.svg":   "no-cache",
	} {
		w := get(t, s, path)
		if w.Code != 200 || w.Header().Get("Cache-Control") != cache {
			t.Errorf("%s: %d %q, want 200 %q", path, w.Code, w.Header().Get("Cache-Control"), cache)
		}
		if csp := w.Header().Get("Content-Security-Policy"); csp != iconCSP {
			t.Errorf("%s: CSP %q, want the sandbox", path, csp)
		}
		if ct := w.Header().Get("Content-Type"); ct != "image/svg+xml" {
			t.Errorf("%s: Content-Type %q", path, ct)
		}
	}
	for _, path := range []string{"/icons/ledger", "/icons/binnacle.yaml", "/icons/..%2fbinnacle.yaml", "/icons/", "/static/icons/"} {
		if w := get(t, s, path); w.Code != 404 {
			t.Errorf("%s: %d, want 404", path, w.Code)
		}
	}

	body := get(t, s, "/").Body.String()
	for _, want := range []string{
		`<img class="ico" src="/static/icons/argo-cd.svg"`, // icon: argo-cd
		`<img class="ico ico-l" src="/icons/ledger.svg"`,   // icons_dir, with its dark version
		`<img class="ico ico-d" src="/icons/ledger-light.svg"`,
		`src="/static/icons/docker.svg"`, // the group's icon
		`<span class="glyph"`,            // pantry has none
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s", want)
		}
	}
}

// UAT 1.31 (the licences' half): /licences names the fonts and icons with their licences, which it links
func TestLicences(t *testing.T) {
	s, _ := newServer(t)
	w := get(t, s, "/licences")
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("/licences: %d", w.Code)
	}
	for _, want := range []string{"dashboard-icons", "Apache License 2.0", "/static/icons/LICENSE-dashboard-icons.txt", "trademarks", "Geist", "IBM Plex Mono", "Atkinson Hyperlegible Next", "SIL Open Font Licence", "htmx", "/static/vendor/LICENSE-htmx.txt"} {
		if !strings.Contains(body, want) {
			t.Errorf("/licences lacks %s", want)
		}
	}
	for _, path := range []string{"/static/icons/LICENSE-dashboard-icons.txt", "/static/fonts/LICENSE-geist.txt"} {
		if w := get(t, s, path); w.Code != 200 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	for _, page := range []string{"/", "/settings"} {
		if !strings.Contains(get(t, s, page).Body.String(), `href="/licences"`) {
			t.Errorf("%s doesn't link /licences", page)
		}
	}
}
