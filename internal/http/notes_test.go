package http

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// UAT 3.2, 3.3 and 3.7, on the example set
func TestNotePages(t *testing.T) {
	s, _ := newServerWithNotes(t, "../../examples/refs")
	body := get(t, s, "/refs").Body.String()
	if strings.Count(body, `href="/refs/notes/cheatsheet-`) != 2 || strings.Contains(body, "README.md") || !strings.Contains(body, "2 pages · 3 notes") {
		t.Errorf("the list isn't the two pages: %s", body)
	}
	if !strings.Contains(body, `id="pinned" hidden`) || !strings.Contains(body, `data-pin="/refs/notes/cheatsheet-git.md" aria-pressed="false" aria-label="Pin Git"`) {
		t.Error("the list's notes can't be pinned")
	}
	body = get(t, s, "/refs/notes/cheatsheet-git.md").Body.String()
	for _, want := range []string{"<h1>Git</h1>", `href="#h-undo"`, `data-copy="git reset --soft HEAD~1"`, `id="L16"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the page has no %s", want)
		}
	}
	if get(t, s, "/refs/notes/README.md").Code != http.StatusOK {
		t.Error("a note that isn't listed has no page")
	}
	for _, p := range []string{"/refs/notes/none.md", "/refs/other/cheatsheet-git.md", "/refs/notes/", "/refs/notes/raw/none.png"} {
		if c := get(t, s, p).Code; c != http.StatusNotFound {
			t.Errorf("%s: %d", p, c)
		}
	}
}

// UAT 3.6, N.2 and X.16: only pictures inside the folder, an SVG can't run anything, and the logs hold no note.
func TestNoteImages(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "notes")
	write := func(p, text string) {
		t.Helper()
		p = filepath.Join(folder, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "# Secretive\n![p](img/a%20b.svg)\n\n<img src=\"../outside.png\"> [s](.git/x.png)\n")
	write("raw/b.md", "# In raw\n")
	write("img/a b.svg", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	write(".git/x.png", "private")
	write("run.sh", "private")
	write("../outside.png", "private")
	if err := os.Symlink("../../outside.png", filepath.Join(folder, "img", "link.png")); err != nil {
		t.Fatal(err)
	}
	s, logs := newServerWithNotes(t, folder)
	body := get(t, s, "/refs/notes/a.md").Body.String()
	if !strings.Contains(body, `src="/refs/notes/raw/img/a%20b.svg"`) || strings.Contains(body, "outside") || strings.Contains(body, ".git") {
		t.Errorf("the pictures: %s", body)
	}
	res := get(t, s, "/refs/notes/raw/img/a%20b.svg")
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(res.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("the SVG: %d %v", res.Code, res.Header())
	}
	if get(t, s, "/refs/notes/raw/b.md").Code != http.StatusOK {
		t.Error("a note in a folder called raw has no page")
	}
	for _, p := range []string{"img/link.png", ".git/x.png", "run.sh", "..%2Foutside.png", "img/..%2F..%2Foutside.png", "img"} {
		res := get(t, s, "/refs/notes/raw/"+p)
		if res.Code == http.StatusOK || strings.Contains(res.Body.String(), "private") {
			t.Errorf("%s was served: %d", p, res.Code)
		}
	}
	for _, private := range []string{"Secretive", "a.md", "a b.svg"} {
		if strings.Contains(logs.String(), private) {
			t.Errorf("the logs hold %q", private)
		}
	}
}
