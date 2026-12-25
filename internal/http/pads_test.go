package http

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adegoodyer/binnacle/internal/live"
	"github.com/adegoodyer/binnacle/internal/pads"
)

func newPadServer(t *testing.T) (*Server, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	dash, err := live.Open("../dashboard/testdata/good/binnacle.yaml", log)
	if err != nil {
		t.Fatal(err)
	}
	store, err := pads.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Log: log, Config: dash, Web: testWeb(t), Pads: store})
	if err != nil {
		t.Fatal(err)
	}
	return s, &logs
}

func ask(t *testing.T, s *Server, method, path, body string, headers ...string) (*httptest.ResponseRecorder, map[string]string) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	var got map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	out := map[string]string{}
	for k, v := range got {
		if v, ok := v.(string); ok {
			out[k] = v
		}
	}
	return w, out
}

// UAT 4.1, 4.2, 4.4 and 4.5 as the page's script uses them, and X.16: nothing written in a pad reaches the logs.
func TestPads(t *testing.T) {
	s, logs := newPadServer(t)
	expect := func(w *httptest.ResponseRecorder, code int) {
		t.Helper()
		if w.Code != code {
			t.Fatalf("got %d, want %d: %s", w.Code, code, w.Body)
		}
	}
	if w := get(t, s, "/pads"); w.Code != 303 || w.Header().Get("Location") != "/pads/scratch" {
		t.Fatalf("/pads: %d to %q", w.Code, w.Header().Get("Location"))
	}
	if b := get(t, s, "/pads/scratch").Body.String(); !strings.Contains(b, `id="pad-text"`) || !strings.Contains(b, `href="/pads"`) {
		t.Error("the page has no editor, or no button in the top bar")
	}
	_, first := ask(t, s, "GET", "/pads/scratch/state", "")
	w, saved := ask(t, s, "PUT", "/pads/scratch", "secret-words <b>&", "If-Match", `"`+first["version"]+`"`)
	expect(w, 200)
	if w.Header().Get("ETag") != `"`+saved["version"]+`"` || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers: %v", w.Header())
	}
	if b := get(t, s, "/pads/scratch").Body.String(); !strings.Contains(b, "secret-words &lt;b&gt;&amp;</textarea>") {
		t.Error("the page doesn't hold the saved text, escaped")
	}
	w, now := ask(t, s, "PUT", "/pads/scratch", "other-secret", "If-Match", `"`+first["version"]+`"`)
	expect(w, 409)
	if now["text"] != "secret-words <b>&" || now["version"] != saved["version"] {
		t.Errorf("a clash answered %v", now)
	}
	w, _ = ask(t, s, "PUT", "/pads/scratch", "x")
	expect(w, 428)
	w, _ = ask(t, s, "PUT", "/pads/nothing", "x", "If-Match", `"a"`)
	expect(w, 404)

	w, _ = ask(t, s, "POST", "/pads", `{"name":"today"}`)
	expect(w, 201)
	w, _ = ask(t, s, "POST", "/pads", `{"name":"today"}`)
	expect(w, 409)
	w, bad := ask(t, s, "POST", "/pads", `{"name":"../../etc/passwd"}`)
	expect(w, 400)
	if !strings.Contains(bad["error"], "1 to 40") {
		t.Errorf("a bad name said %q", bad["error"])
	}
	w, gone := ask(t, s, "DELETE", "/pads/scratch", "")
	expect(w, 200)
	if w := get(t, s, "/pads/scratch"); w.Code != 404 {
		t.Errorf("a deleted pad's page: %d", w.Code)
	}
	w, back := ask(t, s, "POST", "/pads/restore", `{"id":"`+gone["id"]+`"}`)
	expect(w, 200)
	if back["text"] != "secret-words <b>&" {
		t.Errorf("restored %q", back["text"])
	}

	// X.17: too large, with and without a length given
	w, bad = ask(t, s, "PUT", "/pads/scratch", strings.Repeat("a", pads.MaxSize+1), "If-Match", `"a"`)
	expect(w, 413)
	if !strings.Contains(bad["error"], "256 KB") {
		t.Errorf("too large said %q", bad["error"])
	}
	r := httptest.NewRequest("PUT", "/pads/scratch", struct{ *strings.Reader }{strings.NewReader(strings.Repeat("a", pads.MaxSize+1))})
	r.ContentLength = -1
	r.Header.Set("If-Match", `"a"`)
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	expect(w, 413)

	w, _ = ask(t, s, "POST", "/pads/preview", "# secret-title\n[a](b.md) [c](d.sh) ![e](f.png) <img src=x onerror=alert(1)>\n\n<script>alert(1)</script>\n\n```bash\nls # list\n```\n")
	expect(w, 200)
	if b := w.Body.String(); !strings.Contains(b, "secret-title") || strings.Contains(b, "<script") || strings.Contains(b, "onerror") || !strings.Contains(b, `data-copy="ls"`) {
		t.Errorf("preview: %s", b)
	}
	if strings.Contains(logs.String(), "secret") || strings.Contains(logs.String(), "today") {
		t.Errorf("a pad's text or name is in the logs: %s", logs)
	}
}

// Another site's page can't change a pad through your sign-in.
func TestPadsFromAnotherSite(t *testing.T) {
	s, _ := newPadServer(t)
	for _, c := range [][2]string{{"PUT", "/pads/scratch"}, {"DELETE", "/pads/scratch"}, {"POST", "/pads"}, {"POST", "/pads/restore"}, {"POST", "/pads/preview"}, {"POST", "/pads/import"}, {"DELETE", "/pads"}} {
		if w, _ := ask(t, s, c[0], c[1], `{"name":"x"}`, "Sec-Fetch-Site", "cross-site", "If-Match", `"a"`); w.Code != http.StatusForbidden {
			t.Errorf("%s %s from another site: %d", c[0], c[1], w.Code)
		}
	}
}

// UAT 4.7 as Settings uses it: the export imports, a changed pad is kept, and X.16: no name or text reaches the logs.
func TestPadData(t *testing.T) {
	s, logs := newPadServer(t)
	if b := get(t, s, "/settings").Body.String(); !strings.Contains(b, `href="/pads/export.zip"`) || !strings.Contains(b, `id="purge-ask"`) {
		t.Error("Settings has nothing for the pads")
	}
	if _, err := s.opts.Pads.Create("hush", "secret-one"); err != nil {
		t.Fatal(err)
	}
	w := get(t, s, "/pads/export.zip")
	if h := w.Header(); w.Code != 200 || h.Get("Content-Type") != "application/zip" || h.Get("Cache-Control") != "no-store" || !strings.HasPrefix(h.Get("Content-Disposition"), `attachment; filename="binnacle-pads-`) {
		t.Fatalf("export: %d %v", w.Code, h)
	}
	zip := w.Body.String()
	p, _ := s.opts.Pads.Get("hush")
	if _, err := s.opts.Pads.Save("hush", "secret-two", p.Version); err != nil {
		t.Fatal(err)
	}
	w, _ = ask(t, s, "POST", "/pads/import", zip)
	if want := `{"pads":[{"from":"hush","name":"hush-imported","same":false},{"from":"scratch","name":"scratch","same":true}]}`; w.Code != 200 || strings.TrimSpace(w.Body.String()) != want {
		t.Errorf("import: %d %s", w.Code, w.Body)
	}
	for name, text := range map[string]string{"hush": "secret-two", "hush-imported": "secret-one"} {
		if p, err := s.opts.Pads.Get(name); err != nil || p.Text != text {
			t.Errorf("%s: %q %v", name, p.Text, err)
		}
	}
	w, bad := ask(t, s, "POST", "/pads/import", "secret-not-a-zip")
	if w.Code != 422 || !strings.Contains(bad["error"], "isn't a zip") {
		t.Errorf("not a zip: %d %v", w.Code, bad)
	}
	w, bad = ask(t, s, "POST", "/pads/import", strings.Repeat("a", pads.MaxZip+1))
	if w.Code != 413 || !strings.Contains(bad["error"], "5 MB") {
		t.Errorf("too large: %d %v", w.Code, bad)
	}
	if w, _ = ask(t, s, "DELETE", "/pads", ""); w.Code != 204 {
		t.Errorf("purge: %d", w.Code)
	}
	if list, _ := s.opts.Pads.List(); len(list) != 1 || list[0].Text != "" {
		t.Errorf("after a purge: %v", list)
	}
	if strings.Contains(logs.String(), "secret") || strings.Contains(logs.String(), "hush") {
		t.Errorf("a pad's text or name is in the logs: %s", logs)
	}
}

// With nowhere to keep pads, there are no pads.
func TestNoPads(t *testing.T) {
	s, _ := newServer(t)
	if w := get(t, s, "/pads"); w.Code != 404 {
		t.Errorf("/pads: %d", w.Code)
	}
	if strings.Contains(get(t, s, "/settings").Body.String(), "/pads/export.zip") {
		t.Error("Settings offers an export")
	}
	if strings.Contains(get(t, s, "/").Body.String(), `href="/pads"`) {
		t.Error("the top bar links to pads")
	}
}

// UAT 4.6: "!" lists the pads and narrows to them, an ordinary search shows a few under the rest, and X.16 again:
// neither the query nor what it finds reaches the logs.
func TestSearchPads(t *testing.T) {
	s, logs := newPadServer(t)
	for name, text := range map[string]string{
		"scratch": "", "upgrade": "first look\nkubectl drain hush-node # careful\nthen `talosctl hush-cmd` on it",
		"a": "common", "b": "common", "c": "common", "d": "common",
	} {
		if name != "scratch" {
			if _, err := s.opts.Pads.Create(name, text); err != nil {
				t.Fatal(err)
			}
		}
	}
	find := func(q string) []searchResult {
		t.Helper()
		w, res := postSearch(t, s, "application/json", `{"q":"`+q+`"}`)
		if w.Code != 200 || res.Error != "" {
			t.Fatalf("%q: %d %+v", q, w.Code, res)
		}
		return res.Results
	}
	if got := find("!"); len(got) != 6 {
		t.Errorf("! on its own lists every pad: %+v", got)
	}
	got := find("! hush")
	if len(got) != 1 || got[0].Kind != "pad" || got[0].URL != "/pads/upgrade" || got[0].RID != "pad:upgrade" || len(got[0].Lines) != 2 {
		t.Fatalf("lines inside: %+v", got)
	}
	if l := got[0].Lines; l[0].Line != 2 || l[0].Copy != "kubectl drain hush-node # careful" || l[1].Copy != "talosctl hush-cmd" {
		t.Errorf("what is copied: %+v", l)
	}
	if got := find("! upgr"); len(got) != 1 || len(got[0].Lines) != 1 || got[0].Lines[0].Line != 0 || got[0].Lines[0].Text != "first look" {
		t.Errorf("by name: %+v", got)
	}
	if got := find("! scratch"); len(got) != 1 || got[0].Lines != nil {
		t.Errorf("an empty pad: %+v", got)
	}
	if got := find("common"); len(got) != maxPadsShown || got[0].Kind != "pad" {
		t.Errorf("with no prefix: %+v", got)
	}
	for _, q := range []string{"u", "@hush", "#hush", "!hush"} {
		for _, r := range find(q) {
			if r.Kind == "pad" {
				t.Errorf("%q shows a pad: %+v", q, r)
			}
		}
	}
	if strings.Contains(logs.String(), "hush") || strings.Contains(logs.String(), "upgrade") {
		t.Errorf("a search is in the logs: %s", logs)
	}
	if b := get(t, s, "/").Body.String(); !strings.Contains(b, `placeholder="Search links, notes and pads"`) || !strings.Contains(b, "<code>!</code> pads") {
		t.Error("the palette doesn't say that it finds pads")
	}
}

func BenchmarkSearchFullPads(b *testing.B) {
	store, err := pads.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	text := strings.Repeat("kubectl get pods -n demo and some more words\n", pads.MaxSize/45)
	for i := range pads.MaxPads - 1 {
		if _, err := store.Create("pad-"+string(rune('a'+i)), text); err != nil {
			b.Fatal(err)
		}
	}
	s := &Server{opts: Options{Pads: store}}
	for b.Loop() {
		s.searchPads(&searchResponse{}, "demo words", nil, maxPadsShown)
	}
}
