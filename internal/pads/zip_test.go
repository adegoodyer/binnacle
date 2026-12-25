package pads

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func zipped(t *testing.T, files ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		f, err := z.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(files[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func texts(t *testing.T, s *Store) map[string]string {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, p := range list {
		out[p.Name] = p.Text
	}
	return out
}

// UAT 4.7: every pad goes out in a zip and comes back into another binnacle, and a pad with text is never replaced.
func TestExportImport(t *testing.T) {
	from := open(t)
	long := strings.Repeat("n", 40)
	for name, text := range map[string]string{"today": "mine\n", "empty": "", "unicode": "£ → ✓\r\n", long: "long"} {
		if _, err := from.Create(name, text); err != nil {
			t.Fatal(err)
		}
	}
	list, err := from.List()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := WriteZip(&b, list); err != nil {
		t.Fatal(err)
	}
	in, err := ReadZip(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}

	to := open(t)
	if _, err := to.Import(in); err != nil {
		t.Fatal(err)
	}
	if got, want := fmt.Sprint(texts(t, to)), fmt.Sprint(texts(t, from)); got != want {
		t.Errorf("a new binnacle has %s, want %s", got, want)
	}
	again, err := to.Import(in)
	if err != nil || slices.ContainsFunc(again, func(d Imported) bool { return !d.Same }) || len(texts(t, to)) != 5 {
		t.Errorf("the same import again should add nothing: %v %v", again, err)
	}

	p, _ := to.Get("today")
	if _, err := to.Save("today", "theirs", p.Version); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"today-imported", "today-imported-2"} {
		text := fmt.Sprintf("import %d", i)
		if done, err := to.Import([]Pad{{Name: "today", Text: text}}); err != nil || done[0].Name != name {
			t.Errorf("import %d: %v %v, want %s", i, done, err, name)
		}
		if got := texts(t, to); got["today"] != "theirs" || got[name] != text {
			t.Errorf("after import %d: %v", i, got)
		}
	}
	if done, err := to.Import([]Pad{{Name: long, Text: "x"}}); err != nil || done[0].Name != long[:31]+"-imported" {
		t.Errorf("a long name: %v %v", done, err)
	}
}

// An import that doesn't fit adds nothing at all.
func TestImportTooMany(t *testing.T) {
	s := open(t)
	if _, err := s.Create("mine", "text"); err != nil {
		t.Fatal(err)
	}
	var in []Pad
	for i := range MaxPads - 1 {
		in = append(in, Pad{Name: fmt.Sprintf("p%d", i), Text: "x"})
	}
	_, err := s.Import(in)
	want(t, err, ErrZip)
	if got := texts(t, s); len(got) != 2 {
		t.Errorf("some were added: %v", got)
	}
	if _, err := s.Import(in[1:]); err != nil {
		t.Errorf("one fewer fits: %v", err)
	}
}

func TestReadZip(t *testing.T) {
	got, err := ReadZip(zipped(t, "notes/today.md", "a", "__MACOSX/._today.md", "\x00\xff", "picture.png", "\xff", `win\k8s.md`, "b", "folder.md/", ""))
	if err != nil || len(got) != 2 || got[0].Name != "today" || got[1].Name != "k8s" {
		t.Errorf("a folder zipped by hand: %+v %v", got, err)
	}
	var many, files []string
	for i := range MaxPads + 1 {
		many = append(many, fmt.Sprintf("p%d.md", i), "")
	}
	for i := range maxEntries + 1 {
		files = append(files, fmt.Sprintf("%d.txt", i), "")
	}
	bomb := zipped(t, "big.md", strings.Repeat("a", 50<<20))
	if len(bomb) > MaxZip {
		t.Fatal("the bomb is too big to reach the check")
	}
	broken := zipped(t, "a.md", strings.Repeat("some text ", 50))
	copy(broken[40:], "garbagegarbage")
	for name, c := range map[string]struct {
		in   []byte
		says string
	}{
		"not a zip":   {[]byte("hello"), "isn't a zip"},
		"no pads":     {zipped(t, "a.txt", "x"), "no pads"},
		"a bad name":  {zipped(t, "../My Notes.md", "x"), `"My Notes" isn't a pad's name`},
		"a bomb":      {bomb, "over 256 KB"},
		"not text":    {zipped(t, "a.md", "\xff\xfe"), "isn't plain text"},
		"damaged":     {broken, "damaged"},
		"many pads":   {zipped(t, many...), "more than 20 pads"},
		"many files":  {zipped(t, files...), "more than 1000 files"},
		"an old name": {zipped(t, strings.Repeat("x", 500)+".md", ""), "…"},
	} {
		_, err := ReadZip(c.in)
		want(t, err, ErrZip)
		if !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s said %q", name, err)
		}
	}
}

func TestPurge(t *testing.T) {
	s := open(t)
	for _, n := range []string{"a", "b"} {
		if _, err := s.Create(n, "x"); err != nil {
			t.Fatal(err)
		}
	}
	id, err := s.Delete("a")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Purge(); err != nil {
		t.Fatal(err)
	}
	if got := texts(t, s); len(got) != 1 || got[First] != "" {
		t.Errorf("left %v", got)
	}
	_, err = s.Restore(id)
	want(t, err, ErrNotFound)
	if left, _ := os.ReadDir(s.trash); len(left) != 0 {
		t.Errorf("the trash has %v", left)
	}
	s.now = func() time.Time { return time.Now().Add(2 * keep) }
	if n, err := s.Empty(); n != 0 || err != nil {
		t.Errorf("emptying after a purge: %d %v", n, err)
	}
}
