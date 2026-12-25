package search

import (
	"slices"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// UAT 5.2 and 5.6: a page is found by words anywhere in it, at the line with the most of them, and a heading stands for
// the first command under it
func TestPages(t *testing.T) {
	f := refs.Parse("cheatsheet-git.md", "# Git\n```bash\ngit status\n```\n## Stash\nput work in the git stash\n```bash\n# keep it\ngit stash push\n```\n")
	other := refs.Parse("other.md", "# Other\nnothing\n")
	files := []*refs.File{other, f}
	got := Pages(files, "git stash", nil, time.Now(), 0)
	if len(got) != 1 || got[0].File != f || got[0].Line != 9 || !slices.Contains(got[0].Matches, 6) {
		t.Fatalf("git stash: %+v", got)
	}
	if got := Pages(files, "stash status", nil, time.Now(), 0); len(got) != 1 {
		t.Errorf("words in two sections: %+v", got)
	}
	if got := Pages(files, "", nil, time.Now(), 0); len(got) != 2 || got[0].File != other || got[0].Line != 0 {
		t.Errorf("nothing typed: %+v", got)
	}
	// "keep" is only in a comment, and "## Stash" is a heading: both stand for the command
	for _, q := range []string{"keep", "stash !zzz"} {
		if got := Pages(files, q, nil, time.Now(), 0); len(got) != 1 || !slices.Contains(got[0].Matches, 9) {
			t.Errorf("%q: %+v", q, got)
		}
	}
	if w := Words("Git !no 'fuz ^st"); !slices.Equal(w, []string{"git", "st"}) {
		t.Errorf("words: %v", w)
	}
}
