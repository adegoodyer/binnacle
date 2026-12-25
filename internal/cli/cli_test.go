package cli

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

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
	t.Setenv("BINNACLE_CONFIG", "../dashboard/testdata/good/binnacle.yaml")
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

// UAT 1.3: binnacle check accepts a good config and lists every problem in a bad one, exiting 1
func TestCheckCommand(t *testing.T) {
	run := func(args ...string) (string, error) {
		cmd := New(version.Info{Release: "dev", Commit: "unknown"})
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs(append([]string{"check"}, args...))
		err := cmd.Execute()
		return out.String(), err
	}
	out, err := run("../dashboard/testdata/good/binnacle.yaml")
	if err != nil || !strings.Contains(out, "ok: 2 group(s), 4 entries, from 2 file(s)") {
		t.Fatalf("good config: %q, %v", out, err)
	}

	bad := t.TempDir() + "/b.yaml"
	if err := os.WriteFile(bad, []byte("theme: dark\ngroups:\n  - name: A\n    entries:\n      - name: a\n        url: javascript:alert(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = run(bad)
	if err == nil || !strings.Contains(out, "b.yaml:1:") || !strings.Contains(out, "b.yaml:5:") {
		t.Fatalf("bad config: want both problems and an error, got %q, %v", out, err)
	}

	t.Setenv("BINNACLE_CONFIG", "")
	if _, err := run(); err == nil {
		t.Error("no file and no BINNACLE_CONFIG: want an error")
	}
}

// UAT 1.2: serve refuses to start without BINNACLE_CONFIG, or with one that doesn't load, naming the problem
func TestServeNeedsAConfigThatLoads(t *testing.T) {
	serve := func() (string, error) {
		cmd := New(version.Info{Release: "dev", Commit: "unknown"})
		var errOut bytes.Buffer
		cmd.SetErr(&errOut)
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetArgs([]string{"serve"})
		err := cmd.Execute()
		return errOut.String(), err
	}
	t.Setenv("BINNACLE_CONFIG", "")
	if out, err := serve(); err == nil || !strings.Contains(out, "BINNACLE_CONFIG") {
		t.Errorf("no config: %q, %v", out, err)
	}
	t.Setenv("BINNACLE_CONFIG", t.TempDir()+"/missing.yaml")
	if out, err := serve(); err == nil || !strings.Contains(out, "no such file") {
		t.Errorf("a missing config: %q, %v", out, err)
	}
}

// binnacle icons lists the built-in names, filtered, without their dark versions
func TestIconsCommand(t *testing.T) {
	var out bytes.Buffer
	cmd := New(version.Info{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"icons", "Argo"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "argo-cd\n" {
		t.Errorf("icons Argo = %q", got)
	}
	out.Reset()
	cmd.SetArgs([]string{"icons", "github"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "-light") || !strings.Contains(out.String(), "github\n") {
		t.Errorf("icons github = %q", out.String())
	}
}

// binnacle import homer: the config on stdout, the notes on stderr
func TestImportHomerCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	cmd := New(version.Info{})
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"import", "homer", "../../examples/homer/config.yml"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err, errOut.String())
	}
	if !strings.HasPrefix(out.String(), "# yaml-language-server: $schema=") || strings.Contains(out.String(), "note:") {
		t.Errorf("stdout should be only the config:\n%s", out.String())
	}
	if !strings.Contains(errOut.String(), "imported 3 group(s) and 8 entries") || !strings.Contains(errOut.String(), "note: theme: left out") {
		t.Errorf("stderr: %s", errOut.String())
	}
	cmd = New(version.Info{})
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"import", "homer", "no-such-file.yml"})
	if err := cmd.Execute(); err == nil {
		t.Error("a missing file should fail")
	}
}

// UAT X.10: every stage of a connection has a time limit
func TestServerTimeouts(t *testing.T) {
	s := newHTTPServer(context.Background(), ":0", nil)
	for name, d := range map[string]time.Duration{
		"ReadHeaderTimeout": s.ReadHeaderTimeout, "ReadTimeout": s.ReadTimeout, "WriteTimeout": s.WriteTimeout, "IdleTimeout": s.IdleTimeout,
	} {
		if d <= 0 || d > time.Minute {
			t.Errorf("%s is %s", name, d)
		}
	}
}

func TestBadFlagIsSaid(t *testing.T) {
	for name, x := range map[string]struct {
		cmd  *cobra.Command
		args []string
		want string
	}{
		"bn":       {NewSearch(version.Info{}), []string{"--wbe"}, "bn: unknown flag: --wbe - see bn --help"},
		"binnacle": {New(version.Info{}), []string{"check", "--wbe"}, "binnacle: unknown flag: --wbe - see binnacle check --help"},
		"words":    {NewSearch(version.Info{}), []string{"--web", "argo"}, "bn: --web opens the web app and takes no words"},
	} {
		var out bytes.Buffer
		x.cmd.SetErr(&out)
		x.cmd.SetArgs(x.args)
		if err := x.cmd.Execute(); err == nil || !strings.Contains(out.String(), x.want) {
			t.Errorf("%s: %q, %v", name, out.String(), err)
		}
	}
}
