package live

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

const good = "title: Example Lab\ngroups:\n  - name: Apps\n    entries:\n      - name: pantry\n        url: https://pantry.example.internal\n"
const better = "title: Example Lab\ngroups:\n  - name: Apps\n    entries:\n      - name: pantry\n        url: https://pantry.example.internal\n      - name: ledger\n        url: https://ledger.example.internal\n"
const bad = "title: Example Lab\ntheme: dark\n"

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// UAT 1.2 (the loader's half): a config that doesn't load stops Open, with its problems
func TestOpenRefusesABadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binnacle.yaml")
	writeFile(t, path, bad)
	if _, err := Open(path, quiet()); err == nil || !strings.Contains(err.Error(), "theme") {
		t.Fatalf("want the problem, got %v", err)
	}
}

// UAT 1.11: a bad reload keeps the last good dashboard, says why, and sets binnacle_config_valid to 0; a good one
// clears it
func TestReloadKeepsTheLastGood(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binnacle.yaml")
	writeFile(t, path, good)
	c, err := Open(path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	if testutil.ToFloat64(c.valid) != 1 || testutil.ToFloat64(c.entries) != 1 {
		t.Fatal("metrics after Open")
	}

	writeFile(t, path, bad)
	if c.Reload() {
		t.Fatal("a bad config was taken")
	}
	st := c.Status()
	if c.Current() == nil || len(c.Current().Entries()) != 1 || len(st.Problems) == 0 || st.FailedAt.IsZero() {
		t.Fatalf("want the last good dashboard and the problems, got %+v", st)
	}
	if testutil.ToFloat64(c.valid) != 0 || testutil.ToFloat64(c.reloads.WithLabelValues("invalid")) != 1 {
		t.Error("metrics after a bad reload")
	}

	writeFile(t, path, better)
	if !c.Reload() || len(c.Current().Entries()) != 2 || c.Status().Problems != nil {
		t.Fatal("a good reload should be taken and clear the problems")
	}
	if testutil.ToFloat64(c.valid) != 1 || testutil.ToFloat64(c.entries) != 2 {
		t.Error("metrics after a good reload")
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// UAT 1.10 (the app's half): a change to the file is picked up with no restart
func TestWatchPicksUpAChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binnacle.yaml")
	writeFile(t, path, good)
	c, err := Open(path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = c.Watch(ctx) }()
	time.Sleep(100 * time.Millisecond)
	writeFile(t, path, better)
	waitFor(t, "the change", func() bool { return len(c.Current().Entries()) == 2 })
}

// how a ConfigMap mounted as a folder updates: binnacle.yaml is a symlink through ..data, and the update swaps
// ..data to a new folder - the file itself is never written
func TestWatchFollowsAConfigMapSwap(t *testing.T) {
	dir := t.TempDir()
	v1, v2 := filepath.Join(dir, "..2026_v1"), filepath.Join(dir, "..2026_v2")
	for _, v := range []string{v1, v2} {
		if err := os.Mkdir(v, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(v1, "binnacle.yaml"), good)
	writeFile(t, filepath.Join(v2, "binnacle.yaml"), better)
	if err := os.Symlink("..2026_v1", filepath.Join(dir, "..data")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "binnacle.yaml")
	if err := os.Symlink("..data/binnacle.yaml", path); err != nil {
		t.Fatal(err)
	}
	c, err := Open(path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = c.Watch(ctx) }()
	time.Sleep(100 * time.Millisecond)

	// the kubelet's swap: a new symlink beside the old, renamed over it
	if err := os.Symlink("..2026_v2", filepath.Join(dir, "..data_tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "..data_tmp"), filepath.Join(dir, "..data")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the ConfigMap swap", func() bool { return len(c.Current().Entries()) == 2 })
}

// other files in the config's folder - a log, an editor's swap file - don't cause a reload
func TestWatchIgnoresOtherFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "binnacle.yaml")
	writeFile(t, path, good)
	c, err := Open(path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = c.Watch(ctx) }()
	time.Sleep(100 * time.Millisecond)
	for i := 0; i < 5; i++ {
		writeFile(t, filepath.Join(dir, "server.log"), strings.Repeat("x", i+1))
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(2 * settle)
	if n := testutil.ToFloat64(c.reloads.WithLabelValues("ok")) + testutil.ToFloat64(c.reloads.WithLabelValues("invalid")); n != 0 {
		t.Fatalf("%v reloads for changes to another file", n)
	}
	writeFile(t, path, better)
	waitFor(t, "the config's own change", func() bool { return len(c.Current().Entries()) == 2 })
	time.Sleep(2 * settle)
	if n := testutil.ToFloat64(c.reloads.WithLabelValues("ok")); n != 1 {
		t.Errorf("one change, %v reloads", n)
	}
}

// UAT N.7: an included file that is deleted leaves the last good dashboard on the page, with the problem named, and
// putting it back clears it - noticed by the watch, not only by a reload
func TestADeletedIncludeKeepsTheLastGood(t *testing.T) {
	dir := t.TempDir()
	path, inc := filepath.Join(dir, "binnacle.yaml"), filepath.Join(dir, "more.yaml")
	const more = "groups:\n  - name: More\n    entries:\n      - name: ledger\n        url: https://ledger.example.internal\n"
	writeFile(t, path, good+"include: [more.yaml]\n")
	writeFile(t, inc, more)
	c, err := Open(path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = c.Watch(ctx) }()
	time.Sleep(100 * time.Millisecond) // the watch starting
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: %+v", what, c.Status())
			}
		}
	}
	if err := os.Remove(inc); err != nil {
		t.Fatal(err)
	}
	wait("the deletion was not noticed", func() bool { return len(c.Status().Problems) > 0 })
	if n := len(c.Current().Entries()); n != 2 || testutil.ToFloat64(c.valid) != 0 {
		t.Errorf("want the last good dashboard's 2 entries, got %d", n)
	}
	if msg := c.Status().Problems.Error(); !strings.Contains(msg, "more.yaml") {
		t.Errorf("the problem doesn't name the file: %s", msg)
	}
	writeFile(t, inc, more)
	wait("putting it back was not noticed", func() bool { return len(c.Status().Problems) == 0 })
	if testutil.ToFloat64(c.valid) != 1 {
		t.Error("binnacle_config_valid is not 1 again")
	}
}
