package icons

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// a stand-in for the built-in set: github has a version for dark backgrounds, argo-cd doesn't
func builtin() fstest.MapFS {
	svg := &fstest.MapFile{Data: []byte("<svg/>")}
	return fstest.MapFS{
		"static/icons/argo-cd.svg":      svg,
		"static/icons/github.svg":       svg,
		"static/icons/github-light.svg": svg,
		"static/icons/wikijs.svg":       svg,
		"static/icons/grafana.svg":      svg,
	}
}

func dir(t *testing.T, files map[string]int) string {
	t.Helper()
	d := t.TempDir()
	for name, size := range files {
		if err := os.WriteFile(filepath.Join(d, name), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestFind(t *testing.T) {
	d := dir(t, map[string]int{"ledger.svg": 10, "ledger-light.svg": 10, "grafana.png": 10, "pantry.webp": 10})
	s, probs, err := Open(builtin(), d)
	if err != nil || len(probs) > 0 {
		t.Fatal(err, probs)
	}
	for _, tc := range []struct {
		name, pick, url string
		want            Icon
	}{
		{"Argo CD", "", "", Icon{Src: "/static/icons/argo-cd.svg"}},                                       // a name with a space
		{"Wiki.js", "", "", Icon{Src: "/static/icons/wikijs.svg"}},                                        // a name with a dot
		{"GitHub", "", "", Icon{Src: "/static/icons/github.svg", Dark: "/static/icons/github-light.svg"}}, // with its dark version
		{"ledger", "", "", Icon{Src: "/icons/ledger.svg", Dark: "/icons/ledger-light.svg"}},               // from icons_dir
		{"Grafana", "", "", Icon{Src: "/icons/grafana.png"}},                                              // icons_dir beats the built-in set
		{"Deploys", "argo-cd", "", Icon{Src: "/static/icons/argo-cd.svg"}},                                // icon: a built-in name
		{"Food", "pantry", "", Icon{Src: "/icons/pantry.webp"}},                                           // icon: a file's name
		{"Food", "pantry.webp", "", Icon{Src: "/icons/pantry.webp"}},                                      // icon: a file
		{"Food", "argo-cd.svg", "", Icon{Src: "/static/icons/argo-cd.svg"}},                               // icon: a built-in file
		{"Status", "", "https://status.example.com", Icon{Glyph: GlyphLink}},                              // no match
		{"Runbook", "", "https://git.example.com/docs/run.md?plain=1#top", Icon{Glyph: GlyphDoc}},         // a document
		{"Manual", "", "https://example.com/manual.PDF", Icon{Glyph: GlyphDoc}},
		{"Deploys", "doc", "https://deploys.example.internal", Icon{Glyph: GlyphDoc}}, // icon: doc
		{"Ledger", "link", "", Icon{Glyph: GlyphLink}},                                // icon: link beats a match
		{"???", "", "", Icon{Glyph: GlyphLink}},                                       // a name with no letters
	} {
		got, err := s.Find(tc.name, tc.pick, tc.url)
		if err != nil || got != tc.want {
			t.Errorf("Find(%q, %q, %q) = %+v, %v; want %+v", tc.name, tc.pick, tc.url, got, err, tc.want)
		}
	}
	for pick, want := range map[string]string{
		"nope":                          "isn't a built-in icon or a file in icons_dir",
		"https://cdn.example.com/a.svg": "never loads an icon from elsewhere",
		"../secret.svg":                 "not a path or URL",
		`..\secret.svg`:                 "not a path or URL",
	} {
		if _, err := s.Find("a", pick, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("icon %q: want an error with %q, got %v", pick, want, err)
		}
	}
}

// only a file the config loaded as an icon is served, by its exact name - never a stem, a hidden file or a path
func TestLocalFile(t *testing.T) {
	d := dir(t, map[string]int{"ledger.svg": 10, ".hidden.svg": 10})
	if err := os.Mkdir(filepath.Join(d, "..data"), 0o750); err != nil {
		t.Fatal(err)
	}
	s, probs, err := Open(builtin(), d)
	if err != nil || len(probs) > 0 {
		t.Fatal(err, probs)
	}
	if got := s.LocalFile("ledger.svg"); got != filepath.Join(d, "ledger.svg") {
		t.Errorf("ledger.svg: %q", got)
	}
	for _, name := range []string{"ledger", ".hidden.svg", "..data", "../ledger.svg", ""} {
		if got := s.LocalFile(name); got != "" {
			t.Errorf("%q should not be served, got %q", name, got)
		}
	}
	none, _, _ := Open(builtin(), "")
	if none.LocalFile("ledger.svg") != "" {
		t.Error("with no icons_dir nothing is served from it")
	}
}

// a file in icons_dir that can't be an icon is a problem, not something left out quietly
func TestOpenProblems(t *testing.T) {
	d := dir(t, map[string]int{"notes.txt": 5, "huge.png": MaxLocalSize + 1, "pantry.svg": 5, "pantry.png": 5, "ok.ico": 5})
	_, probs, err := Open(builtin(), d)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(probs, "\n")
	for _, want := range []string{"notes.txt isn't an icon", "huge.png is 256 KB, over the 256 KB", "are both called pantry"} {
		if !strings.Contains(all, want) {
			t.Errorf("want %q in:\n%s", want, all)
		}
	}
	if len(probs) != 3 {
		t.Errorf("want 3 problems, got:\n%s", all)
	}
	if _, _, err := Open(builtin(), filepath.Join(d, "gone")); err == nil {
		t.Error("a missing icons_dir should fail")
	}
}

func TestBuiltin(t *testing.T) {
	s, _, _ := Open(builtin(), "")
	if got := strings.Join(s.Builtin(), ","); got != "argo-cd,github,grafana,wikijs" {
		t.Errorf("Builtin() = %s - the -light versions are left out", got)
	}
}

// the real set: every icon is there with the licence beside it, and each dark version has its light one
func TestEmbeddedSet(t *testing.T) {
	s, _, err := Open(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(s.Builtin()); n < 150 {
		t.Errorf("only %d built-in icons", n)
	}
	for n := range s.builtin {
		if base, ok := strings.CutSuffix(n, "-light"); ok && !s.builtin[base] {
			t.Errorf("%s has no %s", n, base)
		}
	}
	for _, want := range []string{"argo-cd", "grafana", "proxmox", "github"} {
		if ic, err := s.Find(want, "", ""); err != nil || ic.Src == "" {
			t.Errorf("%s: %+v %v", want, ic, err)
		}
	}
	if _, err := os.Stat("../../web/static/icons/LICENSE-dashboard-icons.txt"); err != nil {
		t.Error("the icons' licence must sit beside them:", err)
	}
}
