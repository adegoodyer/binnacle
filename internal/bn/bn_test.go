package bn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adegoodyer/binnacle/internal/http"
	"github.com/adegoodyer/binnacle/internal/live"
	"github.com/adegoodyer/binnacle/internal/refs"
	"github.com/adegoodyer/binnacle/internal/search"
	"github.com/adegoodyer/binnacle/internal/version"
	"github.com/adegoodyer/binnacle/web"
)

const git = `# Git
- [Undo](#undo)

## Undo
Take back the last commit.

` + "```bash" + `
# keep the changes
git reset --soft HEAD~1   # undo a commit

git reset --hard HEAD~1   # undo a commit and its changes
git restore file.txt      # undo one file
` + "```" + `

## Branches
| Command | Does |
| ------- | ---- |
| ` + "`git switch -c new`" + ` | a new **branch** |
`

// lab is a folder with a dashboard, some notes and a cli.yaml that names them.
func lab(t *testing.T) (home string, c Config) {
	t.Helper()
	home = t.TempDir()
	write := func(p, text string) {
		t.Helper()
		p = filepath.Join(home, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("lab/binnacle.yaml", `title: Lab
sources:
  refs:
    - name: notes
      path: `+home+`/my notes
      pages: "cheatsheet-*.md"
groups:
  - name: Platform
    entries:
      - name: Git Server
        url: https://git.example.internal
      - name: Graphs
        url: https://graphs.example.internal
`)
	write("my notes/cheatsheet-git.md", git)
	write("my notes/cheatsheet-kubectl.md", "# kubectl\n\n## Undo a rollout\n```bash\nkubectl rollout undo deploy/web\n```\n")
	write("my notes/deep/commit rules.md", "# Commit rules\nundo nothing that is pushed\n")
	write(".config/binnacle/cli.yaml", `config: ~/lab/binnacle.yaml
refs:
  - name: notes
    path: ~/my notes
    pages: "cheatsheet-*.md"
editor: edit {root} {path}:{line}
`)
	c, err := ReadConfig(filepath.Join(home, ".config/binnacle/cli.yaml"), home)
	if err != nil {
		t.Fatal(err)
	}
	return home, c
}

var pressed = map[string]tea.KeyPressMsg{
	"tab": {Code: tea.KeyTab}, "shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift}, "enter": {Code: tea.KeyEnter},
	"esc": {Code: tea.KeyEscape}, "ctrl+c": {Code: 'c', Mod: tea.ModCtrl}, "down": {Code: tea.KeyDown}, "up": {Code: tea.KeyUp},
	"ctrl+right": {Code: tea.KeyRight, Mod: tea.ModCtrl}, "ctrl+left": {Code: tea.KeyLeft, Mod: tea.ModCtrl},
	"shift+down": {Code: tea.KeyDown, Mod: tea.ModShift}, "pgdown": {Code: tea.KeyPgDown},
}

// press sends keys by name, and anything else as typing. It says whether the last one quit.
func press(t *testing.T, m *model, names ...string) bool {
	t.Helper()
	quit := false
	send := func(k tea.KeyPressMsg) {
		_, cmd := m.Update(k)
		quit = false
		if cmd != nil {
			_, quit = cmd().(tea.QuitMsg)
		}
	}
	for _, n := range names {
		if k, ok := pressed[n]; ok {
			send(k)
			continue
		}
		for _, r := range n {
			send(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
	return quit
}

func screen(m *model) string { return ansi.Strip(m.View().Content) }

func labels(rows []row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.label)
	}
	return out
}

// UAT 5.2: the tabs, which keep the search
func TestTabs(t *testing.T) {
	_, c := lab(t)
	m := newModel(Load(c), nil, "", tabPages, "")
	if got := strings.Join(labels(m.rows), ","); got != "git,kubectl,Git Server,Graphs" {
		t.Errorf("the pages tab: %s", got)
	}
	press(t, m, "undo")
	if got := strings.Join(labels(m.rows), ","); got != "git,kubectl" && got != "kubectl,git" {
		t.Errorf("undo on the pages tab: %s", got)
	}
	for _, k := range []string{"ctrl+right", "ctrl+left"} {
		press(t, m, k, k, k)
		if m.input.Value() != "undo" || m.tab != tabSections && k == "ctrl+right" {
			t.Errorf("%s: tab %d, search %q", k, m.tab, m.input.Value())
		}
	}
	m = newModel(Load(c), nil, "", tabSections, "undo")
	if got := labels(m.rows); !slices.Contains(got, "git › Undo") || !slices.Contains(got, "deep/commit rules") {
		t.Errorf("the every section tab: %v", got)
	}
	press(t, m, "zzz")
	if s := screen(m); !strings.Contains(s, "nothing found") {
		t.Errorf("no results: %s", s)
	}
	if press(t, m, "enter") {
		t.Error("Enter with no results quit")
	}
}

// UAT 5.3: the every section tab has what the browser finds, in its order, for the same words and usage
func TestSameAsTheBrowser(t *testing.T) {
	home, c := lab(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dash, err := live.Open(filepath.Join(home, "lab/binnacle.yaml"), log)
	if err != nil {
		t.Fatal(err)
	}
	notes := refs.New(dash, log)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go notes.Run(ctx)
	for end := time.Now().Add(5 * time.Second); len(notes.Current().Sources) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the notes weren't read")
		}
	}
	// the search needs the page's files to be there, not to be real, so the test runs before they are built
	files := fstest.MapFS{"static/dist/manifest.json": {Data: []byte(`{"app.css": "app.css", "app.js": "app.js", "sw.js": "sw.js"}`)}}
	for _, name := range []string{"app.css", "app.js", "sw.js"} {
		files["static/dist/"+name] = &fstest.MapFile{}
	}
	for _, dir := range []string{"templates", "static"} {
		err := fs.WalkDir(web.FS, dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasPrefix(p, "static/dist/") {
				return err
			}
			data, err := fs.ReadFile(web.FS, p)
			files[p] = &fstest.MapFile{Data: data}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	srv, err := http.New(http.Options{Version: version.Info{}, Log: log, Config: dash, Notes: notes, Web: files})
	if err != nil {
		t.Fatal(err)
	}
	src, now := Load(c), time.Now()
	used := map[string]search.Usage{
		"ref:notes/deep/commit rules.md#Commit rules": {Score: 9, Last: now},
		"graphs": {Score: 3, Last: now},
	}
	for _, q := range []string{"undo", "git", "git undo", "# git", "@ git", "reset !hard", "'gsv", "example", "rollout undo", "none of these", "g"} {
		for _, usage := range []map[string]search.Usage{nil, used} {
			sent := map[string]map[string]any{}
			for id, u := range usage {
				sent[id] = map[string]any{"score": u.Score, "last": u.Last.UnixMilli()}
			}
			body, _ := json.Marshal(map[string]any{"q": q, "usage": sent})
			r := httptest.NewRequest(nethttp.MethodPost, "/search", bytes.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			srv.Handler().ServeHTTP(w, r)
			var res struct{ Results []struct{ RID string } }
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			var browser, term []string
			for _, r := range res.Results {
				browser = append(browser, r.RID)
			}
			rows, _ := src.find(tabSections, q, usage, now)
			for _, r := range rows {
				term = append(term, r.rid)
			}
			if !slices.Equal(browser, term) {
				t.Errorf("%q, %d used:\nbrowser  %v\nterminal %v", q, len(usage), browser, term)
			}
		}
	}
}

// UAT 5.5 and 5.6: the preview marks the selected line, and Tab goes through the matches and on to the next row
func TestStepping(t *testing.T) {
	_, c := lab(t)
	m := newModel(Load(c), nil, "", tabSections, "'git undo a commit")
	m.wide, m.high = 140, 30
	if len(m.rows) == 0 || m.rows[0].label != "git › Undo" {
		t.Fatalf("rows: %v", labels(m.rows))
	}
	marked := func() string {
		for _, l := range strings.Split(screen(m), "\n") {
			if _, after, ok := strings.Cut(l, "▶"); ok {
				return strings.TrimSpace(strings.Trim(after, "│ "))
			}
		}
		return ""
	}
	n := len(m.rows[0].matches)
	if n < 2 {
		t.Fatalf("matches: %v", m.rows[0].matches)
	}
	first := marked()
	if !strings.HasPrefix(first, "git reset") || !strings.Contains(screen(m), "/"+string(rune('0'+n))+" ") {
		t.Errorf("marked %q:\n%s", first, screen(m))
	}
	seen := []string{first}
	for range n - 1 {
		press(t, m, "tab")
		seen = append(seen, marked())
	}
	slices.Sort(seen)
	if m.at != 0 || len(slices.Compact(seen)) != n {
		t.Errorf("Tab went through %v, on row %d", seen, m.at)
	}
	press(t, m, "tab")
	if len(m.rows) > 1 && m.at != 1 {
		t.Errorf("Tab after the last match is on row %d", m.at)
	}
	press(t, m, "shift+tab")
	if m.at != 0 || marked() != first {
		t.Errorf("Shift-Tab went to row %d, %q", m.at, marked())
	}
	// both layouts fill the terminal exactly, whatever its size
	for _, size := range [][2]int{{140, 30}, {119, 24}, {80, 24}, {40, 12}, {20, 6}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		lines := strings.Split(m.View().Content, "\n")
		if len(lines) > size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v: a line %d wide: %q", size, w, ansi.Strip(l))
			}
		}
	}
}

// UAT 5.4, 5.7, 5.9 and 5.10, with the editor, browser and clipboard faked
func TestActions(t *testing.T) {
	home, c := lab(t)
	src := Load(c)
	state := filepath.Join(home, "state", "usage.json")
	notes := filepath.Join(home, "my notes")
	var ran []string
	mach := Machine{OS: "linux", Terminal: io.Discard,
		Getenv:   func(k string) string { return map[string]string{"WAYLAND_DISPLAY": "w"}[k] },
		LookPath: func(n string) (string, error) { return n, nil },
		Run: func(in []byte, name string, args ...string) error {
			ran = append([]string{name}, args...)
			if in != nil {
				ran = append(ran, string(in))
			}
			return nil
		}}
	o := Options{Machine: mach, Home: home, Err: io.Discard}
	do := func(tab int, query string, keys ...string) []string {
		t.Helper()
		ran = nil
		m := newModel(src, nil, "", tab, query)
		quit := press(t, m, keys...)
		if err := m.chosen.do(src, c, o, state); err != nil {
			t.Fatal(err)
		}
		if !quit {
			t.Errorf("%v didn't quit", keys)
		}
		return ran
	}
	page := filepath.Join(notes, "cheatsheet-git.md")
	for _, x := range []struct {
		query, key string
		want       []string
	}{
		{"# reset soft", "enter", []string{"edit", notes, page + ":9"}},
		{"# reset soft", "ctrl+c", []string{"wl-copy", "git reset --soft HEAD~1"}},
		{"# switch", "ctrl+c", []string{"wl-copy", "git switch -c new"}},
		{"graphs", "enter", []string{"xdg-open", "https://graphs.example.internal"}},
		{"graphs", "ctrl+c", []string{"wl-copy", "https://graphs.example.internal"}},
		{"# reset soft", "esc", nil},
	} {
		if got := do(tabSections, x.query, x.key); !slices.Equal(got, x.want) {
			t.Errorf("%q %s: %q, not %q", x.query, x.key, got, x.want)
		}
	}
	if u := readUsage(state); u["graphs"].Count != 2 || u["ref:notes/cheatsheet-git.md#Undo"].Count != 2 || len(u) != 3 {
		t.Errorf("usage: %+v", u)
	}

	// bn <page>
	getenv := mach.Getenv
	o.Machine.Getenv = func(k string) string {
		if k == "XDG_STATE_HOME" {
			return filepath.Join(home, "s")
		}
		return getenv(k)
	}
	for word, want := range map[string]string{"git": "cheatsheet-git.md:1", "kube": "cheatsheet-kubectl.md:1"} {
		ran = nil
		o.Words = []string{word}
		if err := Run(o); err != nil || len(ran) != 3 || filepath.Base(ran[2]) != want {
			t.Errorf("bn %s: %q %v", word, ran, err)
		}
	}
	if src.PageNamed("t") != nil || src.PageNamed("commit rules") != nil {
		t.Error("a word in two names, or in a note that isn't a page, opened one")
	}

	// a source that isn't here
	c.Refs = append(c.Refs, RefFolder{Name: "gone", Path: filepath.Join(home, "gone")})
	m := newModel(Load(c), nil, "", tabPages, "graphs")
	if s := screen(m); !strings.Contains(s, "gone not found: ") || len(m.rows) != 1 {
		t.Errorf("a missing folder: %s", s)
	}
}

// UAT 5.8: each machine's clipboard
func TestCopy(t *testing.T) {
	for name, x := range map[string]struct {
		env   map[string]string
		os    string
		tools string
		want  string
	}{
		"wsl":            {map[string]string{"WSL_DISTRO_NAME": "u", "WAYLAND_DISPLAY": "w"}, "linux", "clip.exe wl-copy", "clip.exe \xff\xfe\xa3\x00"},
		"wayland":        {map[string]string{"WAYLAND_DISPLAY": "w", "DISPLAY": ":0"}, "linux", "wl-copy xclip", "wl-copy £"},
		"x11":            {map[string]string{"DISPLAY": ":0"}, "linux", "wl-copy xclip", "xclip £"},
		"mac":            {nil, "darwin", "pbcopy", "pbcopy £"},
		"ssh":            {map[string]string{"SSH_CONNECTION": "a b", "DISPLAY": ":0"}, "linux", "xclip", "\x1b]52;c;wqM=\x07"},
		"no tool":        {map[string]string{"DISPLAY": ":0"}, "linux", "", "\x1b]52;c;wqM=\x07"},
		"a failing tool": {map[string]string{"DISPLAY": ":0"}, "linux", "xclip!", "\x1b]52;c;wqM=\x07"},
	} {
		var got bytes.Buffer
		m := Machine{OS: x.os, Terminal: &got, Getenv: func(k string) string { return x.env[k] },
			LookPath: func(n string) (string, error) {
				if strings.Contains(x.tools, n) {
					return n, nil
				}
				return "", errors.New("none")
			},
			Run: func(in []byte, name string, _ ...string) error {
				if strings.Contains(x.tools, name+"!") {
					return errors.New("no display")
				}
				got.WriteString(name + " " + string(in))
				return nil
			}}
		if err := m.Copy("£"); err != nil || got.String() != x.want {
			t.Errorf("%s: %q %v", name, got.String(), err)
		}
	}
	if err := (Machine{}).Open("file:///etc/passwd"); err == nil {
		t.Error("a link that isn't a web address was opened")
	}
}

// Every line of a note is drawn once, marked where it is, and can't change the terminal.
func TestPreview(t *testing.T) {
	f := refs.Parse("a.md", git+"\nesc \x1b[2J\x1b]52;c;eA==\x07 end\n")
	whole := refs.Section{Start: 1, End: len(f.Lines)}
	lines := draw(f, whole, "")
	var text []string
	for _, l := range lines {
		text = append(text, ansi.Strip(l.text))
	}
	all := strings.Join(text, "\n")
	for _, want := range []string{"  git reset --soft HEAD~1   # undo a commit", "git switch -c new  a new branch", "────"} {
		if !strings.Contains(all, want) {
			t.Errorf("the preview has no %q:\n%s", want, all)
		}
	}
	for _, not := range []string{"```", "](#undo)", "**"} {
		if strings.Contains(all, not) {
			t.Errorf("the preview has %q:\n%s", not, all)
		}
	}
	wrapped, at := fit(lines, 24, 11, regexp.MustCompile("(?i)hard"))
	if at < 0 || !strings.Contains(wrapped[at], "▶") || !strings.Contains(strings.Join(wrapped, ""), invert+"hard"+noInv) {
		t.Errorf("the selected line is at %d:\n%s", at, strings.Join(wrapped, "\n"))
	}
	for _, l := range wrapped {
		if ansi.StringWidth(l) > 24 {
			t.Errorf("too wide: %q", l)
		}
	}
	if raw := strings.Join(wrapped, ""); strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\x1b]52") {
		t.Error("a note's own escape codes reach the terminal")
	}
	if got := highlight([]string{"x = 1", "", "y"}, "python", "monokai"); len(got) != 3 {
		t.Errorf("a themed block: %q", got)
	}
}

func TestConfig(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, "cli.yaml")
	for text, want := range map[string]string{
		"":                      "names nothing to search",
		"confg: a":              "not found",
		"refs: [{name: a}]":     "needs a name and a path",
		"config: a\neditor: vi": "editor needs {path}",
		"refs: [{name: a, path: b}, {name: a, path: c}]": "two refs",
	} {
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadConfig(p, home); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if _, err := ReadConfig(filepath.Join(home, "none.yaml"), home); err == nil || !strings.Contains(err.Error(), "for example") {
		t.Errorf("no file: %v", err)
	}
	env := func(string) string { return "" }
	if got := ConfigPath(env, "/h"); got != "/h/.config/binnacle/cli.yaml" {
		t.Error(got)
	}
	// a damaged history is started again, and one more use is added to it
	u := filepath.Join(home, "x", "usage.json")
	if err := recordUse(u, "a", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(u, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := recordUse(u, "a", time.Now()); err != nil || readUsage(u)["a"].Count != 1 {
		t.Errorf("a damaged history: %v %v", readUsage(u), err)
	}
}

// The preview is a box: every line of it is as wide as the space it is given.
func TestPreviewBoxIsStraight(t *testing.T) {
	m := newModel(&Sources{}, nil, "", 0, "")
	for _, wide := range []int{40, 81, 120} {
		for i, l := range m.preview(wide, 8) {
			if got := ansi.StringWidth(l); got != wide {
				t.Errorf("line %d of a box %d wide is %d wide: %q", i, wide, got, l)
			}
		}
	}
}

func TestWeb(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, "cli.yaml")
	var ran []string
	run := func(yaml string) error {
		ran = nil
		if err := os.WriteFile(file, []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		return Run(Options{Web: true, Home: home, Err: io.Discard, Machine: Machine{
			Getenv: func(k string) string {
				return map[string]string{"BINNACLE_CLI_CONFIG": file, "WSL_DISTRO_NAME": "Ubuntu"}[k]
			},
			LookPath: func(n string) (string, error) { return n, nil },
			Run:      func(_ []byte, name string, args ...string) error { ran = append([]string{name}, args...); return nil },
		}})
	}
	// the dashboard's config isn't there, which doesn't matter to --web
	if err := run("config: gone.yaml\nweb: https://lab.example.internal\n"); err != nil || !slices.Equal(ran, []string{"wslview", "https://lab.example.internal"}) {
		t.Errorf("ran %q: %v", ran, err)
	}
	for yaml, want := range map[string]string{
		"config: gone.yaml\n":                            "add the web app's address to " + file,
		"config: gone.yaml\nweb: lab.example.internal\n": "isn't a web address",
		"config: gone.yaml\nweb: file:///etc/passwd\n":   "isn't a web address",
	} {
		if err := run(yaml); err == nil || !strings.Contains(err.Error(), want) || ran != nil {
			t.Errorf("%q: %v, ran %q", yaml, err, ran)
		}
	}
}
