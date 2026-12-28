package beacons

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func add(t *testing.T, s *Store, text string) Beacon {
	t.Helper()
	b, err := s.Add(text)
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return b
}

// UAT 7.1: the address is found wherever it is in the text, and the rest is the note
func TestParse(t *testing.T) {
	for in, want := range map[string][2]string{
		"https://example.com/a":                             {"https://example.com/a", ""},
		"  HTTPS://Example.COM  ":                           {"https://example.com/", ""},
		"example.com/docs read this #k8s":                   {"https://example.com/docs", "read this #k8s"},
		"https://example.com/a read this\nand this":         {"https://example.com/a", "read this\nand this"},
		"Kubernetes 1.36 (https://example.com/a).":          {"https://example.com/a", "Kubernetes 1.36 (\n)."},
		"look: https://example.com/a, then deploy":          {"https://example.com/a", "look:\n, then deploy"},
		"https://example.com/a_(b)":                         {"https://example.com/a_(b)", ""},
		"https://example.com/?utm_source=x&id=2&fbclid=abc": {"https://example.com/?id=2", ""},
		"https://example.com/?utm_source=x":                 {"https://example.com/", ""},
		"https://example.com/a#part":                        {"https://example.com/a#part", ""},
		"http://192.168.1.10:8006/":                         {"http://192.168.1.10:8006/", ""},
	} {
		addr, _, err := Parse(in)
		if err != nil || addr != want[0] {
			t.Errorf("%q: address %q, want %q (%v)", in, addr, want[0], err)
		}
	}
	if _, note, _ := Parse("https://example.com/a read this\nand this"); note != "read this\nand this" {
		t.Errorf("note %q", note)
	}
	for _, in := range []string{"", "a note with no address", "v1.36", "ftp://example.com", "javascript:alert(1)", "https://", "https://me:secret@example.com/", "https://example.com/" + strings.Repeat("a", maxURL)} {
		if addr, _, err := Parse(in); err == nil {
			t.Errorf("%.40q was taken as %q", in, addr)
		}
	}
	if _, _, err := Parse("https://example.com " + strings.Repeat("a", MaxNote+1)); !errors.Is(err, ErrNote) {
		t.Errorf("a long note: %v", err)
	}
}

func TestTags(t *testing.T) {
	b := Beacon{Note: "read before the #Upgrade, see issue #123 and a#b\n#k8s/cilium #upgrade"}
	if got := b.Tags(); !slices.Equal(got, []string{"upgrade", "k8s/cilium"}) {
		t.Errorf("tags %v", got)
	}
	whole := ""
	for _, p := range b.Parts() {
		whole += p.Text
	}
	if whole != b.Note {
		t.Errorf("the parts lose text: %q", whole)
	}
}

// UAT 7.2, 7.5: what is saved is there after a restart, once, newest first
func TestStore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := add(t, s, "https://example.com/a first #one")
	b := add(t, s, "https://example.com/b")
	if again, err := s.Add("https://example.com/a?utm_medium=mail second"); !errors.Is(err, ErrExists) || again.ID != a.ID || again.Note != "first #one" {
		t.Errorf("the same address again: %+v %v", again, err)
	}
	if b, err = s.Describe(b.ID, "  A\n title ", strings.Repeat("d", 700)); err != nil || b.Title != "A title" || len([]rune(b.Description)) != maxDescription {
		t.Errorf("described: %+v %v", b, err)
	}
	if b, _ = s.Describe(b.ID, "Another", ""); b.Title != "A title" {
		t.Error("a page's title replaced the one there")
	}
	edited, err := s.Edit(b.ID, b.Version(), "Mine", "", "a note")
	if err != nil || edited.Title != "Mine" {
		t.Fatalf("edit: %+v %v", edited, err)
	}
	if _, err := s.Edit(b.ID, b.Version(), "Lost", "", ""); !errors.Is(err, ErrClash) {
		t.Errorf("an edit from an old version: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "beacons", ".save-1"), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if l := s.List(); len(l) != 2 || l[0].Title != "Mine" || l[1].Note != "first #one" {
		t.Errorf("after a restart: %+v", l)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "beacons", ".save-*")); left != nil {
		t.Errorf("left behind: %v", left)
	}
	if err := os.WriteFile(s.path(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Error("a broken file was opened, and the next save would have replaced it")
	}
}

// UAT 7.6: a deleted beacon comes back until a month has gone
func TestDelete(t *testing.T) {
	s := open(t)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	a := add(t, s, "https://example.com/a")
	if err := s.Delete(a.ID); err != nil || len(s.List()) != 0 {
		t.Fatalf("delete: %v, %d left", err, len(s.List()))
	}
	if err := s.Delete(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if b, err := s.Restore(a.ID); err != nil || b.Deleted != nil || len(s.List()) != 1 {
		t.Fatalf("restore: %+v %v", b, err)
	}
	_ = s.Delete(a.ID)
	add(t, s, "https://example.com/a")
	if _, err := s.Restore(a.ID); !errors.Is(err, ErrExists) {
		t.Errorf("restored beside the same address: %v", err)
	}
	now = now.Add(29 * 24 * time.Hour)
	if n, err := s.Empty(); n != 0 || err != nil {
		t.Errorf("emptied early: %d %v", n, err)
	}
	now = now.Add(48 * time.Hour)
	if n, err := s.Empty(); n != 1 || err != nil || len(s.List()) != 1 {
		t.Errorf("emptied: %d %v", n, err)
	}
}

// UAT 7.8: an export goes into another binnacle, twice without doubling
func TestExportImport(t *testing.T) {
	s, other := open(t), open(t)
	a := add(t, s, "https://example.com/a keep #one")
	if _, err := s.Describe(a.ID, "A", "About a"); err != nil {
		t.Fatal(err)
	}
	_ = s.Delete(add(t, s, "https://example.com/gone").ID)
	file, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	add(t, other, "https://example.com/b")
	if added, same, err := other.Import(file); added != 1 || same != 0 || err != nil {
		t.Fatalf("import: %d %d %v", added, same, err)
	}
	if added, same, err := other.Import(file); added != 0 || same != 1 || err != nil {
		t.Errorf("import again: %d %d %v", added, same, err)
	}
	i := slices.IndexFunc(other.List(), func(b Beacon) bool { return b.URL == a.URL })
	if i < 0 || other.List()[i].Title != "A" || other.List()[i].Note != "keep #one" {
		t.Errorf("imported: %+v", other.List())
	}
	for _, bad := range []string{"", "{}", `[{"url":"https://example.com/new"},{"url":"javascript:alert(1)"}]`} {
		if _, _, err := other.Import([]byte(bad)); !errors.Is(err, ErrFile) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if len(other.List()) != 2 {
		t.Error("part of a bad file was imported")
	}
	if err := other.Purge(); err != nil || len(other.List()) != 0 {
		t.Errorf("purge: %v", err)
	}
}
