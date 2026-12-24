package pads

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

func want(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got error %v, want %v", got, want)
	}
}

// UAT 4.1: scratch exists on first start, and a 21st pad is refused.
func TestCreate(t *testing.T) {
	s := open(t)
	if ps, err := s.List(); err != nil || len(ps) != 1 || ps[0].Name != First {
		t.Fatalf("first start: %v %v", ps, err)
	}
	_, err := s.Create(First, "")
	want(t, err, ErrExists)
	for i := 1; i < MaxPads; i++ {
		if _, err := s.Create(fmt.Sprintf("pad-%d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.Create("one-more", "")
	want(t, err, ErrFull)
}

// UAT N.3: a bad name is refused before any file is touched.
func TestNames(t *testing.T) {
	s := open(t)
	for _, n := range []string{"../../etc/passwd", ".trash", "CON", "", strings.Repeat("a", 41), "a/b", "a.b", "a\n", "é"} {
		_, err := s.Get(n)
		want(t, err, ErrName)
		_, err = s.Create(n, "x")
		want(t, err, ErrName)
		_, err = s.Save(n, "x", "")
		want(t, err, ErrName)
		_, err = s.Delete(n)
		want(t, err, ErrName)
		_, err = s.Restore(n + ".1")
		want(t, err, ErrNotFound)
	}
}

// UAT 4.4 and X.17: a save from an old version is refused with the pad as it is now, and so is one that is too large.
func TestSave(t *testing.T) {
	s := open(t)
	start, err := s.Get(First)
	want(t, err, nil)
	mine, err := s.Save(First, "from the phone", start.Version)
	want(t, err, nil)
	now, err := s.Save(First, "from the desktop", start.Version)
	want(t, err, ErrClash)
	if now.Text != "from the phone" || now.Version != mine.Version {
		t.Errorf("a clash gave %+v", now)
	}
	if again, err := s.Save(First, "from the phone", start.Version); err != nil || again.Version != mine.Version {
		t.Errorf("the same save twice: %v", err)
	}
	_, err = s.Save(First, strings.Repeat("a", MaxSize+1), mine.Version)
	want(t, err, ErrTooLarge)
	_, err = s.Save("nothing", "x", "")
	want(t, err, ErrNotFound)

	var wg sync.WaitGroup
	won := make(chan string, 20)
	for i := range 20 {
		wg.Go(func() {
			if p, err := s.Save(First, fmt.Sprint("save ", i), mine.Version); err == nil {
				won <- p.Text
			}
		})
	}
	wg.Wait()
	if len(won) != 1 {
		t.Fatalf("%d of 20 saves from the same version were accepted", len(won))
	}
	if p, _ := s.Get(First); p.Text != <-won {
		t.Errorf("the pad holds %q", p.Text)
	}
}

// UAT 4.5: a deleted pad can be brought back for 30 days.
func TestTrash(t *testing.T) {
	s := open(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	p, _ := s.Get(First)
	_, err := s.Save(First, "keep me", p.Version)
	want(t, err, nil)
	id, err := s.Delete(First)
	want(t, err, nil)
	_, err = s.Get(First)
	want(t, err, ErrNotFound)

	// a new pad has taken the name: nothing is overwritten
	_, err = s.Create(First, "new")
	want(t, err, nil)
	_, err = s.Restore(id)
	want(t, err, ErrExists)
	now = now.Add(time.Second)
	_, err = s.Delete(First)
	want(t, err, nil)
	if p, err := s.Restore(id); err != nil || p.Text != "keep me" {
		t.Fatalf("restored %q, %v", p.Text, err)
	}
	id, _ = s.Delete(First)

	now = now.Add(keep)
	if n, err := s.Empty(); n != 0 || err != nil {
		t.Fatalf("emptied %d after 30 days exactly, %v", n, err)
	}
	now = now.Add(time.Second)
	if n, err := s.Empty(); n != 2 || err != nil {
		t.Fatalf("emptied %d after 30 days, %v", n, err)
	}
	_, err = s.Restore(id)
	want(t, err, ErrNotFound)
}

// UAT N.4: a process killed in the middle of a save leaves the old text or the new. The test runs itself as the process.
func TestKilled(t *testing.T) {
	texts := []string{strings.Repeat("a", MaxSize), strings.Repeat("b", MaxSize)}
	if dir := os.Getenv("PADS_KILL_DIR"); dir != "" {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := s.Get(First)
		for i := 0; ; i++ {
			if p, err = s.Save(First, texts[i%2], p.Version); err != nil {
				t.Fatal(err)
			}
		}
	}
	dir := t.TempDir()
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	for i := range 15 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestKilled$") //nolint:gosec // this test's own binary
		cmd.Env = append(os.Environ(), "PADS_KILL_DIR="+dir)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(60+7*i) * time.Millisecond)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Get(First)
		if err != nil || (p.Text != "" && p.Text != texts[0] && p.Text != texts[1]) {
			t.Fatalf("kill %d left %d bytes that are neither text, %v", i, len(p.Text), err)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "pads", ".save-*")); len(left) > 0 {
			t.Errorf("kill %d left %v", i, left)
		}
	}
	s, _ := Open(dir)
	if p, _ := s.Get(First); p.Text == "" {
		t.Error("no save finished before a kill, so this proved nothing")
	}
}
