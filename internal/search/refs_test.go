package search

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/refs"
)

func readNotes(t *testing.T, dir string) *refs.Index {
	t.Helper()
	s, err := refs.Read(dashboard.RefSource{Name: "notes", Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	return &refs.Index{Sources: []*refs.Source{s}}
}

func TestRefs(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"git/worktrees.md": "# Git worktrees\nintro\n## Rebase onto master\nRebase the branch before merging.\n```bash\n# rebase, from the worktree\ncd .worktrees/<name>\ngit fetch\ngit rebase origin/master\n```\n## Remove\n```bash\ngit worktree remove <path>\n```\n",
		"git/history.md":   "# Git history\n## Rebase\n```bash\ngit rebase -i HEAD~3\n```\n",
		// a title that matches best has no command, and the contents only repeat it
		"git/stash.md": "# Git Stash\n- [Git Stash](#git-stash)\n  - [Commands](#commands)\n## Commands\n```bash\ngit stash push\n```\n",
		"prose.md":     "# Naming hosts\nName a host after its job.\n",
		"kubectl.md":   "# kubectl\n## Restart\n```bash\nkubectl rollout restart deployment/web\n```\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ix := readNotes(t, dir)
	now := time.Now()
	for q, want := range map[string]string{
		"worktree rebase":         "Rebase onto master | git rebase origin/master", // UAT 3.5: the page's words count too
		"REBASE master":           "Rebase onto master | git rebase origin/master",
		"rebase !master":          "Rebase | git rebase -i HEAD~3",
		"git stash":               "Commands | git stash push",
		"naming hosts":            "Naming hosts | # Naming hosts",
		"rollout":                 "Restart | kubectl rollout restart deployment/web",
		"^kubectl web$":           "Restart | kubectl rollout restart deployment/web",
		"restart 'kbctlrlt":       "Restart | kubectl rollout restart deployment/web",
		"nothing-has-this rebase": "",
		"":                        "",
		"!rebase":                 "",
	} {
		got := ""
		if r := Refs(ix, q, nil, now, 10); len(r) > 0 {
			got = r[0].Section.Heading + " | " + r[0].Text
			if strings.TrimSpace(r[0].File.Lines[r[0].Line-1]) != r[0].Text {
				t.Errorf("%q: line %d isn't %q", q, r[0].Line, r[0].Text)
			}
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", q, got, want)
		}
	}
	// a section used often comes first
	usage := map[string]Usage{"ref:notes/git/history.md#Rebase": {Score: 8, Last: now}}
	if r := Refs(ix, "git rebase", usage, now, 10); r[0].Section.Heading != "Rebase" {
		t.Errorf("a used section isn't first: %q", r[0].Section.Heading)
	}
}

func TestTop(t *testing.T) {
	var rs []Ref
	for i, s := range []float64{1, 3, 2, 2, 5, 2, 1} {
		rs = append(rs, Ref{Line: i, Score: s})
	}
	got := ""
	for _, r := range top(rs, 4) {
		got += fmt.Sprint(r.Line, " ")
	}
	if got != "1 2 3 4 " {
		t.Errorf("kept %s", got)
	}
}

// UAT N.10: 10,000 files index in under 10 s, and 95 of 100 searches take under 100 ms. The limit here is five times
// that, because the build machines are shared and slower: it catches a search that has become slow, not a busy machine.
// The measured times are in the output of go test -v.
func TestTenThousandNotes(t *testing.T) {
	dir := t.TempDir()
	words := strings.Fields("kubectl rollout restart deployment git rebase origin docker compose volume prune terraform plan vault token secret namespace ingress certificate postgres backup restore")
	for i := range 10000 {
		sub := filepath.Join(dir, fmt.Sprintf("d%02d", i%50))
		if i < 50 {
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# Note %d\n", i)
		for s := range 6 {
			fmt.Fprintf(&b, "## %s %s\n```bash\n", words[(i+s)%len(words)], words[(i*7+s)%len(words)])
			for l := range 8 {
				// mostly words of the note's own, as real notes have, with a common one in every fourth line
				w := fmt.Sprintf("w%d", (i*31+s*7+l)%5000)
				if l%4 == 0 {
					w = words[(i*3+s+l)%len(words)]
				}
				fmt.Fprintf(&b, "%s x%d --option-%d some/longer/path/to/a/file\n", w, (i*17+l)%3000, l)
			}
			b.WriteString("```\n")
		}
		if err := os.WriteFile(filepath.Join(sub, fmt.Sprintf("n%d.md", i)), []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	ix := readNotes(t, dir)
	if d := time.Since(start); d > 10*time.Second*raceSlowdown {
		t.Errorf("indexing took %s", d)
	} else {
		t.Logf("indexed %d files in %s", len(ix.Sources[0].Files), d)
	}
	var took []time.Duration
	for i := range 100 {
		w := words[i%len(words)]
		q := w[:min(len(w), 3+i%4)] + " " + words[(i*5+1)%len(words)]
		// the quickest of three, so that a busy machine's pauses aren't counted as the search's
		best := time.Hour
		for range 3 {
			start := time.Now()
			Refs(ix, q, nil, start, 50)
			best = min(best, time.Since(start))
		}
		took = append(took, best)
	}
	sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })
	t.Logf("search: median %s, p95 %s", took[50], took[94])
	if took[94] > 500*time.Millisecond*raceSlowdown {
		t.Errorf("p95 is %s", took[94])
	}
}

// A heading with every word stands for its first command, ahead of a sentence under it that happens to have them too.
func TestHeadingBeatsProse(t *testing.T) {
	ix := readNotes(t, "../../examples/refs")
	got := Refs(ix, "undo", nil, time.Now(), 5)
	if len(got) == 0 || got[0].Text != "git reset --soft HEAD~1" || len(got[0].Matches) != 2 {
		t.Errorf("undo finds %+v", got)
	}
}
