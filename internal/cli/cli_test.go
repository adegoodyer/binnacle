package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/adegoodyer/binnacle/internal/version"
)

func TestVersionCommand(t *testing.T) {
	cmd := New(version.Info{Release: "v1.2.3", Commit: "1a2b3c4d"})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"version"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "v1.2.3 (1a2b3c4d)" {
		t.Errorf("version printed %q", got)
	}
}

// UAT 0.9 / 1.2 style: a bad setting stops the start, naming the variable.
func TestServeRefusesABadSetting(t *testing.T) {
	t.Setenv("BINNACLE_LISTEN", "nonsense")
	cmd := New(version.Info{Release: "dev", Commit: "unknown"})
	var errOut bytes.Buffer
	cmd.SetErr(&errOut)
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"serve"})
	if err := cmd.Execute(); err == nil || !strings.Contains(errOut.String(), "BINNACLE_LISTEN") {
		t.Fatalf("want a refusal naming BINNACLE_LISTEN, got %v / %q", err, errOut.String())
	}
}

// A version file that can't be read stops the start, naming the variable - a broken deploy shows at once.
func TestServeRefusesABadVersionFile(t *testing.T) {
	t.Setenv("BINNACLE_VERSION_FILE", t.TempDir()+"/missing.json")
	cmd := New(version.Info{Release: "dev", Commit: "unknown"})
	var errOut bytes.Buffer
	cmd.SetErr(&errOut)
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"serve"})
	if err := cmd.Execute(); err == nil || !strings.Contains(errOut.String(), "BINNACLE_VERSION_FILE") {
		t.Fatalf("want a refusal naming BINNACLE_VERSION_FILE, got %v / %q", err, errOut.String())
	}
}
