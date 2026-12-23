package version

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "version.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadFile(t *testing.T) {
	i, err := ReadFile(write(t, `{"release":"sha-1a2b3c4d","commit":"1a2b3c4d"}`))
	if err != nil || i.Release != "sha-1a2b3c4d" || i.Commit != "1a2b3c4d" {
		t.Fatalf("got %+v, %v", i, err)
	}
	if i, err := ReadFile(write(t, `{"release":"v0.1.0"}`)); err != nil || i.Commit != "unknown" {
		t.Errorf("no commit: got %+v, %v", i, err)
	}
}

func TestReadFileRefuses(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":   `release: v0.1.0`,
		"no release": `{"commit":"1a2b3c4d"}`,
		"too large":  `{"release":"` + strings.Repeat("x", 5000) + `"}`,
	} {
		if _, err := ReadFile(write(t, body)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, err := ReadFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("missing file: want an error")
	}
}
