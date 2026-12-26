package http

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/live"
	"github.com/adegoodyer/binnacle/internal/refs"
)

func newServerWithNotes(t *testing.T, folder string) (*Server, *bytes.Buffer) {
	t.Helper()
	config := filepath.Join(t.TempDir(), "binnacle.yaml")
	if err := os.WriteFile(config, []byte("title: Lab\nsources:\n  refs:\n    - name: notes\n      path: "+folder+"\n      pages: \"cheatsheet-*.md\"\ngroups:\n  - name: Links\n    entries:\n      - name: Git\n        url: https://git.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	dash, err := live.Open(config, log)
	if err != nil {
		t.Fatal(err)
	}
	notes := refs.New(dash, log)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // index once, then stop
	notes.Run(ctx)
	s, err := New(Options{Log: log, Config: dash, Notes: notes, Web: testWeb(t)})
	if err != nil {
		t.Fatal(err)
	}
	return s, &logs
}

// The notes go by their folder's name when there is one folder, and by "Notes" when there are more.
func TestNotesName(t *testing.T) {
	s, _ := newServerWithNotes(t, "../../examples/refs")
	d := s.opts.Config.Current()
	d.Refs[0].Name = "quick-ref"
	if b := get(t, s, "/refs").Body.String(); !strings.Contains(b, `aria-label="Quick-ref"`) || !strings.Contains(b, "<title>Quick-ref - Lab</title>") || !strings.Contains(b, "Search links and quick-ref") {
		t.Error("one folder: the page doesn't use its name")
	}
	d.Refs = append(d.Refs, d.Refs[0])
	if b := get(t, s, "/refs").Body.String(); !strings.Contains(b, `aria-label="Notes"`) || !strings.Contains(b, "Search links and notes") {
		t.Error("two folders: the page doesn't say Notes")
	}
}

// UAT 3.2, on the example set, and X.16: the logs never hold a note's text.
func TestSearchingNotes(t *testing.T) {
	s, logs := newServerWithNotes(t, "../../examples/refs")
	_, res := postSearch(t, s, "application/json", `{"q":"#undo reset"}`)
	if len(res.Results) == 0 {
		t.Fatalf("nothing found: %+v", res)
	}
	r := res.Results[0]
	if r.Kind != "ref" || strings.Join(r.Label, " · ") != "Git · Undo" || r.URL != "/refs/notes/cheatsheet-git.md" || r.Where != "cheatsheet-git.md" ||
		r.Lines[r.Best] != (noteLine{Line: 16, Text: "git reset --soft HEAD~1", Copy: "git reset --soft HEAD~1"}) {
		t.Errorf("first result: %+v", r)
	}
	// with no prefix the links come first and a few notes follow; "@" leaves them out
	if _, res := postSearch(t, s, "application/json", `{"q":"git"}`); len(res.Results) < 2 || res.Results[0].Kind != "link" || res.Results[1].Kind != "ref" || len(res.Results) > 1+maxNotes {
		t.Errorf("git: %+v", res.Results)
	}
	if _, res := postSearch(t, s, "application/json", `{"q":"@git"}`); len(res.Results) != 1 {
		t.Errorf("@git: %+v", res.Results)
	}
	if _, res := postSearch(t, s, "application/json", `{"q":"g"}`); len(res.Results) != 1 {
		t.Errorf("one letter: %+v", res.Results)
	}
	if _, res := postSearch(t, s, "application/json", `{"q":"#reflog lists"}`); len(res.Results) == 0 || !strings.HasPrefix(res.Results[0].Lines[0].Text, "`git reflog` lists where") || res.Results[0].Lines[0].Copy != "git reflog" {
		t.Errorf("a list item: %+v", res.Results)
	}
	// a comment stands for the command under it
	if _, res := postSearch(t, s, "application/json", `{"q":"#merged branch remote"}`); len(res.Results) == 0 || res.Results[0].Lines[res.Results[0].Best].Copy != "git branch -d <branch>" {
		t.Errorf("a comment: %+v", res.Results)
	}
	if body := get(t, s, "/metrics").Body.String(); !strings.Contains(body, `binnacle_refs_files{source="notes"} 3`) {
		t.Error("the metrics don't count the notes")
	}
	for _, private := range []string{"reset", "Undo", "cheatsheet"} {
		if strings.Contains(logs.String(), private) {
			t.Errorf("the logs hold %q", private)
		}
	}
}

func TestSettingsShowsTheNotes(t *testing.T) {
	s, _ := newServerWithNotes(t, "../../examples/refs")
	if body := get(t, s, "/settings").Body.String(); !strings.Contains(body, "notes - 3 files") || !strings.Contains(body, time.Now().Format("2 Jan")) {
		t.Error("Settings doesn't describe the notes")
	}
	s, _ = newServerWithNotes(t, filepath.Join(t.TempDir(), "not-cloned-yet"))
	if body := get(t, s, "/settings").Body.String(); !strings.Contains(body, "can&#39;t be read yet") && !strings.Contains(body, "can't be read yet") {
		t.Error("Settings doesn't say the folder is missing")
	}
}
