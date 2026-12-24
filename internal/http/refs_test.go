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

// UAT 3.2, on the example set, and X.16: the logs never hold a note's text.
func TestSearchingNotes(t *testing.T) {
	s, logs := newServerWithNotes(t, "../../examples/refs")
	_, res := postSearch(t, s, "application/json", `{"q":"#undo reset"}`)
	if len(res.Results) == 0 {
		t.Fatalf("nothing found: %+v", res)
	}
	r := res.Results[0]
	if r.Kind != "ref" || strings.Join(r.Label, " · ") != "Git · Undo" || r.Text != "git reset --soft HEAD~1" ||
		r.URL != "/refs/notes/cheatsheet-git.md#L16" || r.Where != "notes/cheatsheet-git.md:16" {
		t.Errorf("first result: %+v", r)
	}
	if _, res := postSearch(t, s, "application/json", `{"q":"git reset"}`); len(res.Results) != 0 {
		t.Errorf("notes came back without the #: %+v", res)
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
