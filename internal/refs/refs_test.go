package refs

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

const (
	commitA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	commitB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParse(t *testing.T) {
	f := parse("notes/git.md", "intro\n# Git `basics`\ntext\n```bash\n# a comment, not a heading\ngit status\n```\n## [Undo](#undo) ##\n- item\n   ```\n   # still not\n   ```\n#hashtag\n### \nend\n")
	var got []string
	for _, s := range f.Sections {
		got = append(got, fmt.Sprintf("%d %q %d-%d", s.Level, s.Heading, s.Start, s.End))
	}
	want := []string{`0 "" 1-1`, `1 "Git basics" 2-7`, `2 "Undo" 8-13`, `3 "" 14-15`}
	if strings.Join(got, "; ") != strings.Join(want, "; ") {
		t.Errorf("sections:\n got %v\nwant %v", got, want)
	}
	if f.Title != "Git basics" {
		t.Errorf("title %q", f.Title)
	}
	if !f.Code[5] || f.Code[3] || f.Code[7] {
		t.Errorf("code lines: %v", f.Code)
	}
	if f := parse("a/no-heading.md", "just text"); f.Title != "no-heading" || len(f.Sections) != 1 {
		t.Errorf("a file with no heading: %q, %d sections", f.Title, len(f.Sections))
	}
	if f := parse("empty.md", ""); len(f.Sections) != 0 {
		t.Errorf("an empty file has %d sections", len(f.Sections))
	}
}

// UAT 3.2, on the example set: the pattern's files are pages, and every file is indexed.
func TestTheExampleNotes(t *testing.T) {
	s, err := Read(dashboard.RefSource{Name: "notes", Path: "../../examples/refs", Pages: "cheatsheet-*.md"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Pages()) != 2 || len(s.Files) != 3 {
		t.Errorf("%d pages of %d files, want 2 of 3", len(s.Pages()), len(s.Files))
	}
}

func TestWhatIsRead(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "cheat-a.md"), "# A")
	write(t, filepath.Join(dir, "deep", "cheat-b.md"), "# B")
	write(t, filepath.Join(dir, "deep", "scan.txt"), "not a note")
	write(t, filepath.Join(dir, ".git", "x.md"), "# hidden")
	write(t, filepath.Join(dir, "huge.md"), strings.Repeat("x", maxFile+1))
	outside := filepath.Join(t.TempDir(), "secret.md")
	write(t, outside, "# outside")
	if err := os.Symlink(outside, filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	s, err := Read(dashboard.RefSource{Name: "n", Path: dir, Pages: "cheat-*.md"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range s.Files {
		got = append(got, fmt.Sprintf("%s:%v", f.Path, f.Page))
	}
	if strings.Join(got, " ") != "cheat-a.md:true deep/cheat-b.md:false" || s.Skipped != 1 {
		t.Errorf("read %v, skipped %d", got, s.Skipped)
	}
}

func TestCommit(t *testing.T) {
	dir := t.TempDir()
	if c := commit(filepath.Join(dir, commitA)); c != commitA {
		t.Errorf("git-sync's folder name: %q", c)
	}
	write(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(dir, ".git", "packed-refs"), "# pack-refs\n"+commitB+" refs/heads/main\n")
	if c := commit(dir); c != commitB {
		t.Errorf("a packed branch: %q", c)
	}
	write(t, filepath.Join(dir, ".git", "refs", "heads", "main"), commitA+"\n")
	if c := commit(dir); c != commitA {
		t.Errorf("a branch: %q", c)
	}
	write(t, filepath.Join(dir, ".git", "HEAD"), "ref: ../../secret\n")
	if c := commit(dir); c != "" {
		t.Errorf("a branch outside .git: %q", c)
	}
	if c := commit(t.TempDir()); c != "" {
		t.Errorf("not a checkout: %q", c)
	}
}

type config struct {
	d atomic.Pointer[dashboard.Dashboard]
}

func (c *config) Current() *dashboard.Dashboard { return c.d.Load() }

func notes(rs ...dashboard.RefSource) (*Notes, *config) {
	c := &config{}
	c.d.Store(&dashboard.Dashboard{Refs: rs})
	return New(c, slog.New(slog.NewTextHandler(io.Discard, nil))), c
}

// git-sync's way: each commit in a folder of its own, and a link swapped to the new one. UAT N.9: an index already
// taken doesn't change.
func TestFollowsASwap(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "notes")
	n, c := notes(dashboard.RefSource{Name: "notes", Path: link})
	n.refresh(true) // before the first clone there is no folder
	if len(n.Current().Sources) != 0 {
		t.Fatal("notes from a folder that isn't there")
	}
	swap := func(commit, body string) {
		t.Helper()
		write(t, filepath.Join(root, ".worktrees", commit, "git.md"), body)
		tmp := filepath.Join(root, "tmp")
		if err := os.Symlink(filepath.Join(".worktrees", commit), tmp); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, link); err != nil {
			t.Fatal(err)
		}
		n.refresh(false)
	}
	swap(commitA, "# One")
	first := n.Current()
	if first.Sources[0].Commit != commitA || first.Sources[0].Files[0].Title != "One" {
		t.Fatalf("after the first clone: %+v", first.Sources[0])
	}
	swap(commitB, "# Two")
	if got := n.Current().Sources[0]; got.Commit != commitB || got.Files[0].Title != "Two" {
		t.Errorf("after the swap: %s %q", got.Commit, got.Files[0].Title)
	}
	if first.Sources[0].Files[0].Title != "One" {
		t.Error("the swap changed an index already in use")
	}
	// the folder goes away: the last notes stay
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	n.refresh(true)
	if len(n.Current().Sources) != 1 || n.Current().Sources[0].Commit != commitB {
		t.Error("the last notes were lost with the folder")
	}
	c.d.Store(&dashboard.Dashboard{})
	n.refresh(false)
	if len(n.Current().Sources) != 0 {
		t.Error("a source taken out of the config is still there")
	}
}

func TestFollowsAnEditInPlace(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "deep", "a.md"), "# Before")
	n, _ := notes(dashboard.RefSource{Name: "n", Path: dir})
	n.refresh(true)
	same := n.Current()
	n.refresh(true)
	if n.Current() != same {
		t.Error("indexed again though nothing changed")
	}
	write(t, filepath.Join(dir, "deep", "a.md"), "# Afterwards")
	n.refresh(true)
	if got := n.Current().Sources[0].Files[0].Title; got != "Afterwards" {
		t.Errorf("after an edit: %q", got)
	}
}

func TestRunIndexesAtOnce(t *testing.T) {
	n, _ := notes(dashboard.RefSource{Name: "notes", Path: "../../examples/refs"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.Run(ctx)
	for end := time.Now().Add(5 * time.Second); len(n.Current().Sources) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no notes after 5 s")
		}
	}
}
