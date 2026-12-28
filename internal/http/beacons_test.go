package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adegoodyer/binnacle/internal/beacons"
)

type fakeTitles struct{}

func (fakeTitles) Fetch(_ context.Context, addr string) (string, string, error) {
	if strings.Contains(addr, "slow") {
		return "", "", errors.New("timed out: " + addr)
	}
	return "Title of <" + addr + ">", "What it is about", nil
}

func newBeaconServer(t *testing.T) (*Server, func() string) {
	t.Helper()
	s, logs := newServer(t)
	store, err := beacons.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o := s.opts
	o.Beacons, o.Titles = store, fakeTitles{}
	if s, err = New(o); err != nil {
		t.Fatal(err)
	}
	return s, logs.String
}

func askBeacons(t *testing.T, s *Server, method, path, body string, headers ...string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// UAT 7.1 to 7.6: saving fetches the title, a failure still saves, the page shows it, tags filter, edits and undo
func TestBeacons(t *testing.T) {
	s, logs := newBeaconServer(t)
	code, a := askBeacons(t, s, "POST", "/beacons", `{"text":"https://example.com/a read it <b>soon</b> #k8s"}`)
	if code != 200 || a["name"] != "Title of <https://example.com/a>" {
		t.Fatalf("save: %d %v", code, a)
	}
	if code, b := askBeacons(t, s, "POST", "/beacons", `{"text":"https://slow.example.com/b"}`); code != 200 || b["name"] != "slow.example.com/b" {
		t.Errorf("a site that doesn't answer: %d %v", code, b)
	}
	if strings.Contains(logs(), "slow.example.com") {
		t.Error("an address is in the log")
	}
	if code, b := askBeacons(t, s, "POST", "/beacons", `{"text":"https://example.com/a"}`); code != 200 || b["exists"] != true || b["id"] != a["id"] {
		t.Errorf("the same again: %d %v", code, b)
	}
	if code, b := askBeacons(t, s, "POST", "/beacons", `{"text":"nothing here"}`); code != 422 || b["error"] == "" {
		t.Errorf("no address: %d %v", code, b)
	}
	page := get(t, s, "/beacons").Body.String()
	for _, want := range []string{`href="https://example.com/a"`, "Title of &lt;https://example.com/a&gt;", "read it &lt;b&gt;soon&lt;/b&gt; ", `<a class="b-tag" href="/beacons?tag=k8s">#k8s</a>`, `href="/beacons?tag=k8s">#k8s<span class="n">1</span>`, `All<span class="n">2</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if tagged := get(t, s, "/beacons?tag=K8S").Body.String(); strings.Contains(tagged, "slow.example.com") || !strings.Contains(tagged, "https://example.com/a") {
		t.Error("the tag doesn't filter")
	}
	id := a["id"].(string)
	b := s.opts.Beacons.List()[1]
	if code, _ := askBeacons(t, s, "PUT", "/beacons/"+id, `{"version":"`+b.Version()+`","title":"Mine","description":"","note":""}`); code != 200 {
		t.Errorf("edit: %d", code)
	}
	if code, _ := askBeacons(t, s, "PUT", "/beacons/"+id, `{"version":"old","title":"Lost"}`); code != 409 {
		t.Errorf("an edit from an old version: %d", code)
	}
	if code, _ := askBeacons(t, s, "DELETE", "/beacons/"+id, ""); code != 204 || strings.Contains(get(t, s, "/beacons").Body.String(), "Mine") {
		t.Errorf("delete: %d", code)
	}
	if code, _ := askBeacons(t, s, "POST", "/beacons/"+id+"/restore", ""); code != 200 || !strings.Contains(get(t, s, "/beacons").Body.String(), "Mine") {
		t.Errorf("undo: %d", code)
	}
}

// UAT N.20: another site can't save, change or delete, and an address with text in it only fills the box
func TestBeaconsFromElsewhere(t *testing.T) {
	s, _ := newBeaconServer(t)
	for _, r := range [][2]string{{"POST", "/beacons"}, {"POST", "/beacons/import"}, {"PUT", "/beacons/1"}, {"DELETE", "/beacons/1"}, {"DELETE", "/beacons"}, {"POST", "/beacons/1/restore"}} {
		if code, _ := askBeacons(t, s, r[0], r[1], `{"text":"https://example.com"}`, "Sec-Fetch-Site", "cross-site"); code != 403 {
			t.Errorf("%s %s from another site: %d", r[0], r[1], code)
		}
	}
	body := get(t, s, "/beacons?text=https://example.com/%3Cscript%3E").Body.String()
	if !strings.Contains(body, "https://example.com/&lt;script&gt;</textarea>") || len(s.opts.Beacons.List()) != 0 {
		t.Error("what was shared isn't in the box, or was saved")
	}
	if m := get(t, s, "/manifest.webmanifest").Body.String(); !strings.Contains(m, `"share_target":{"action":"/beacons"`) {
		t.Errorf("the manifest: %s", m)
	}
}

func TestBeaconPagesAndFile(t *testing.T) {
	s, _ := newBeaconServer(t)
	var in []string
	for i := range 120 {
		in = append(in, fmt.Sprintf(`{"url":"https://example.com/%03d","note":"#all","created":"2026-12-01T00:%02d:%02dZ"}`, i, i/60, i%60))
	}
	if code, n := askBeacons(t, s, "POST", "/beacons/import", "["+strings.Join(in, ",")+"]"); code != 200 || n["added"] != 120.0 {
		t.Fatalf("import: %d %v", code, n)
	}
	for path, want := range map[string][]string{
		"/beacons":                {"/119", "/070", `href="/beacons?page=2">Older`},
		"/beacons?page=2&tag=all": {"/069", "/020", `href="/beacons?tag=all">Newer`, `href="/beacons?page=3&amp;tag=all">Older`},
		"/beacons?page=99":        {"/019", "/000", `href="/beacons?page=2">Newer`},
	} {
		body := get(t, s, path).Body.String()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %s", path, w)
			}
		}
	}
	if w := get(t, s, "/beacons/export.json"); w.Code != 200 || strings.Count(w.Body.String(), `"url"`) != 120 {
		t.Errorf("export: %d", w.Code)
	}
	if code, _ := askBeacons(t, s, "DELETE", "/beacons", ""); code != 204 || len(s.opts.Beacons.List()) != 0 {
		t.Errorf("purge: %d", code)
	}
}

// UAT 7.4: beacons are in the search with everything else, and alone after "*"
func TestBeaconSearch(t *testing.T) {
	s, _ := newBeaconServer(t)
	for _, text := range []string{"https://example.com/cilium notes #network", "https://example.org/other"} {
		if _, err := s.opts.Beacons.Add(text); err != nil {
			t.Fatal(err)
		}
	}
	find := func(q string) string {
		b, _ := json.Marshal(map[string]string{"q": q})
		r := httptest.NewRequest("POST", "/search", strings.NewReader(string(b)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Body.String()
	}
	for q, want := range map[string][2]bool{"network": {true, false}, "*network": {true, false}, "*": {true, true}, "* other": {false, true}, "@network": {false, false}, "": {false, false}} {
		got := find(q)
		if strings.Contains(got, "example.com/cilium") != want[0] || strings.Contains(got, "example.org/other") != want[1] {
			t.Errorf("%q: %s", q, got)
		}
	}
}

func TestNoBeacons(t *testing.T) {
	s, _ := newServer(t)
	if code := get(t, s, "/beacons").Code; code != 404 {
		t.Errorf("/beacons with nowhere to keep them: %d", code)
	}
	if b := get(t, s, "/").Body.String(); strings.Contains(b, "/beacons") {
		t.Error("the page links to beacons there can't be")
	}
	if m := get(t, s, "/manifest.webmanifest").Body.String(); strings.Contains(m, "share_target") {
		t.Error("the app offers to take shares it can't keep")
	}
}
