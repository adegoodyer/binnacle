package http

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adegoodyer/binnacle/web"
)

// UAT 1.32, X.11 (the server's half): the manifest names the app and its icons, all of them there, and the page
// loads it with credentials, so it works behind a login proxy
func TestManifest(t *testing.T) {
	s, _ := newServer(t)
	w := get(t, s, "/manifest.webmanifest")
	var m struct {
		Name, Display string
		Icons         []struct{ Src, Sizes, Purpose string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || w.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: %v %q", err, w.Header().Get("Content-Type"))
	}
	if m.Name != "Example Lab" || m.Display != "standalone" {
		t.Errorf("manifest: %+v", m)
	}
	have := map[string]bool{}
	for _, i := range m.Icons {
		have[i.Sizes+i.Purpose] = true
		if c := get(t, s, i.Src).Code; c != 200 {
			t.Errorf("%s: %d", i.Src, c)
		}
	}
	if !have["192x192"] || !have["512x512"] || !have["512x512maskable"] {
		t.Errorf("icons: %+v", m.Icons)
	}
	body := get(t, s, "/").Body.String()
	for _, want := range []string{`<link rel="manifest" href="/manifest.webmanifest" crossorigin="use-credentials">`, `rel="apple-touch-icon"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s", want)
		}
	}
}

// the worker is never cached by the browser, carries this release's id and files, and keeps only files that exist
func TestServiceWorker(t *testing.T) {
	s, _ := newServer(t)
	w := get(t, s, "/sw.js")
	body := w.Body.String()
	if w.Header().Get("Cache-Control") != "no-cache" || !strings.HasPrefix(body, `const BUILD = "`+s.buildID()+`";`) || !strings.HasSuffix(body, "/* the worker */") {
		t.Fatalf("/sw.js: %q\n%s", w.Header().Get("Cache-Control"), body)
	}
	line := strings.Split(body, "\n")[1]
	var pre []string
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(line, "const PRECACHE = "), ";")), &pre); err != nil {
		t.Fatal(err)
	}
	for _, p := range pre {
		if c := get(t, s, p).Code; c != 200 {
			t.Errorf("precached %s: %d", p, c)
		}
	}
	other, _ := newServer(t)
	other.opts.Version.Commit = "ffffffff"
	if other.buildID() == s.buildID() {
		t.Error("another commit has the same cache name")
	}
	layout, _ := fs.ReadFile(web.FS, "templates/layout.html")
	if !strings.Contains(string(layout), htmxPath) {
		t.Errorf("the layout loads another htmx than the worker keeps (%s)", htmxPath)
	}

	s.opts.ServiceWorkerOff = true
	if off := get(t, s, "/sw.js").Body.String(); !strings.Contains(off, "registration.unregister()") || strings.Contains(off, "PRECACHE") {
		t.Errorf("BINNACLE_SW_OFF: %s", off)
	}
}

// UAT 1.33: designed 404, 500 and offline pages; a wrong method on a real path is still a 405
func TestErrorPages(t *testing.T) {
	s, _ := newServer(t)
	if w := get(t, s, "/nowhere"); w.Code != 404 || !strings.Contains(w.Body.String(), "Not found</h1>") || !strings.Contains(w.Body.String(), "<footer") {
		t.Errorf("404: %d", w.Code)
	}
	if w := get(t, s, "/offline"); w.Code != 200 || !strings.Contains(w.Body.String(), "data-offline-page") {
		t.Errorf("offline: %d", w.Code)
	}
	delete(s.pages, "settings") // a page that can't be rendered
	if w := get(t, s, "/settings"); w.Code != 500 || !strings.Contains(w.Body.String(), "Something went wrong</h1>") || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("500: %d", w.Code)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/licences", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /licences: %d", w.Code)
	}
}

// UAT 1.29, 1.31: /privacy says what is kept, with the deployment's own paragraphs, and is linked from the footer and
// Settings; about names the config's files, without where the server keeps them
func TestPrivacyAndAbout(t *testing.T) {
	s, _ := newServer(t)
	s.opts.Config.Current().Privacy = []string{"Logs are kept <7 days>."}
	if b := get(t, s, "/privacy").Body.String(); !strings.Contains(b, "Logs are kept &lt;7 days&gt;.") || !strings.Contains(b, "Kept in this browser") {
		t.Error("/privacy lacks its text or the config's")
	}
	settings := get(t, s, "/settings").Body.String()
	if !strings.Contains(settings, "binnacle.yaml, apps.yaml") || strings.Contains(settings, "testdata") {
		t.Error("about should name the config's files, without their folder")
	}
	for _, p := range []string{"/", "/settings", "/licences"} {
		if !strings.Contains(get(t, s, p).Body.String(), `href="/privacy"`) {
			t.Errorf("%s doesn't link /privacy", p)
		}
	}
}
