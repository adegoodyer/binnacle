package dashboard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// UAT 1.3, 1.5, 1.6, 1.7, 1.8: the example config loads, includes merge into one group, and an app's links resolve
func TestLoadGood(t *testing.T) {
	d, probs := Load("testdata/good/binnacle.yaml")
	if probs != nil {
		t.Fatalf("problems:\n%v", probs)
	}
	if d.Title != "Example Lab" || d.Footer != "© 2026 Example" || d.WebSearch == "" || len(d.Files) != 2 {
		t.Errorf("settings: %+v", d)
	}
	if d.Check.Interval != 30*time.Second || d.Check.Timeout != 3*time.Second || d.Check.Hosts[0] != "*.example.internal" {
		t.Errorf("check: %+v", d.Check)
	}
	if len(d.Groups) != 2 || d.Groups[0].Name != "Platform" || d.Groups[1].Name != "Apps" {
		t.Fatalf("groups: %+v", d.Groups)
	}
	apps := d.Groups[1].Entries
	if len(apps) != 2 || apps[0].Name != "pantry" || apps[1].Name != "ledger" {
		t.Fatalf("Apps should hold pantry, then ledger from the include: %+v", apps)
	}

	ledger := apps[1]
	if ledger.ID != "ledger" || strings.Join(ledger.Envs, ",") != "dev,staging,prod" || !strings.HasSuffix(ledger.File, "apps.yaml") || ledger.Line == 0 {
		t.Errorf("ledger: %+v", ledger)
	}
	want := map[string]map[string]string{
		"open":     {"dev": "https://ledger.dev.example.internal", "staging": "https://ledger.staging.example.internal", "prod": "https://ledger.example.com"},
		"admin":    {"dev": "https://ledger.dev.example.internal/admin", "staging": "https://ledger.staging.example.internal/admin", "prod": "https://ledger.prod.example.internal/admin"},
		"database": {"prod": "https://db.example.internal/?server=ledger-prod"},
	}
	if len(ledger.Rows) != 3 || ledger.Rows[0].Kind != "open" || ledger.Rows[1].Kind != "admin" || ledger.Rows[2].Kind != "database" {
		t.Fatalf("rows in order: %+v", ledger.Rows)
	}
	for _, r := range ledger.Rows {
		for env, u := range want[r.Kind] {
			if r.URLs[env] != u {
				t.Errorf("%s %s = %q, want %q", r.Kind, env, r.URLs[env], u)
			}
		}
	}
	if ledger.CheckURL("staging") != "http://web.ledger-staging.svc/healthz" {
		t.Errorf("check url: %q", ledger.CheckURL("staging"))
	}

	pantry := apps[0]
	if len(pantry.Envs) != 0 || pantry.Rows[0].URLs[""] != "https://pantry.example.internal" || pantry.CheckURL("") != "" {
		t.Errorf("a single link: %+v", pantry)
	}
	// UAT 1.27 (the matching): icon: picks a built-in icon, a group can have one, a file in icons_dir is matched by
	// the entry's name with its dark version beside it, and an entry with no match gets the link glyph
	if ic := d.Groups[0].Entries[0].Image; ic.Src != "/static/icons/argo-cd.svg" || ic.Dark != "" {
		t.Errorf("Deploys' icon: %+v", ic)
	}
	if g := d.Groups[1].Image; g == nil || g.Src != "/static/icons/docker.svg" {
		t.Errorf("the Apps group's icon: %+v", g)
	}
	if ic := ledger.Image; ic.Src != "/icons/ledger.svg" || ic.Dark != "/icons/ledger-light.svg" {
		t.Errorf("ledger's icon from icons_dir: %+v", ic)
	}
	if ic := pantry.Image; ic.Src != "" || ic.Glyph != "link" {
		t.Errorf("pantry has no icon, so the link glyph: %+v", ic)
	}

	deploys := d.Groups[0].Entries[0]
	if len(deploys.Links) != 2 || deploys.Links[0].Name != "dashboard" || deploys.Links[1].Name != "runbook" {
		t.Errorf("links in the order written: %+v", deploys.Links)
	}
	if status := d.Groups[0].Entries[1]; !status.NoCheck || status.ID != "status-page" {
		t.Errorf("check: false and the id: %+v", status)
	}
}

// write puts files in a temporary folder and returns the path of the first
func write(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	first := ""
	for i := 0; i+1 < len(files); i += 2 {
		p := filepath.Join(dir, files[i])
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[i+1]), 0o600); err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = p
		}
	}
	return first
}

// UAT 1.3, 1.4, N.8, N.16: every mistake is reported, each with its file and line, and nothing loads
func TestLoadProblems(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []string
		want  []string // each must appear in some problem, as "file:line: text" or part of it
	}{
		{"an unknown field", []string{"b.yaml", "title: x\ngroups:\n  - name: A\n    entries:\n      - name: a\n        url: https://a.example.internal\n        colour: red\n"},
			[]string{"b.yaml:7:", "colour"}},
		{"an unknown top-level field", []string{"b.yaml", "title: x\ntheme: dark\n"}, []string{"b.yaml:2:", "theme"}},
		{"a value that isn't a choice", []string{"b.yaml", "title: x\npage_links: text\n"}, []string{"b.yaml:2:", "page_links", "icons", "words"}},
		{"a wrong type", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://a.example.internal\n        keys: lk\n"},
			[]string{"b.yaml:6:", "keys"}},
		{"an unknown placeholder", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://{foo}.example.internal\n"},
			[]string{"b.yaml:4:", "unknown placeholder {foo}"}},
		{"{env} without envs", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://a.{env}.example.internal\n"},
			[]string{"b.yaml:4:", "uses {env} but has no envs"}},
		{"{env} in a version without envs", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://a.example.internal\n        version: https://a.{env}.example.internal/version.json\n"},
			[]string{"b.yaml:", "uses {env} but has no envs"}},
		{"a version field with no url", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://a.example.internal\n        version: {field: data.version}\n"},
			[]string{"b.yaml:", "version"}},
		{"an undefined environment set", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        envs: standard\n        url: https://a.{env}.example.internal\n"},
			[]string{"b.yaml:4:", `no environment set "standard"`}},
		{"a duplicate name across files", []string{"b.yaml", "include: [more.yaml]\ngroups:\n  - name: A\n    entries:\n      - name: Ledger\n        url: https://a.example.internal\n",
			"more.yaml", "groups:\n  - name: B\n    entries:\n      - name: ledger\n        url: https://b.example.internal\n"},
			[]string{"more.yaml:4:", "already used at", "b.yaml:5"}},
		{"a duplicate key", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://a.example.internal\n        keys: [x]\n      - name: b\n        url: https://b.example.internal\n        keys: [x]\n"},
			[]string{"b.yaml:7:", `the key "x" is already used`}},
		{"a javascript: link", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: javascript:alert(1)\n"},
			[]string{"b.yaml:4:", "isn't an http or https URL"}},
		{"a link with no scheme", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: a.example.internal\n"},
			[]string{"isn't an http or https URL"}},
		{"search without {q}", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://a.example.internal\n        keys: [a]\n        search: https://a.example.internal/find\n"},
			[]string{"needs {q}"}},
		{"search without keys", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://a.example.internal\n        search: https://a.example.internal/?q={q}\n"},
			[]string{"search needs keys"}},
		{"an override outside the envs", []string{"b.yaml", "envs: {s: [dev, prod]}\ngroups:\n  - name: A\n    entries:\n      - name: a\n        envs: s\n        url: https://a.{env}.example.internal\n        override: {test: https://t.example.internal}\n"},
			[]string{`"test" isn't one of its environments`}},
		{"a missing include", []string{"b.yaml", "include: [gone.yaml]\n"}, []string{"gone.yaml: no such file"}},
		{"an include with settings", []string{"b.yaml", "include: [more.yaml]\n", "more.yaml", "title: no\ngroups: []\n"},
			[]string{"more.yaml:1:", "title"}},
		{"an include of itself", []string{"b.yaml", "include: [b.yaml]\n"}, []string{"b.yaml:1:", "included twice"}},
		{"a too-short interval", []string{"b.yaml", "check: {interval: 1s}\n"}, []string{"at least 5s"}},
		{"a timeout longer than the interval", []string{"b.yaml", "check: {interval: 10s, timeout: 20s}\n"}, []string{"longer than check.interval"}},
		{"a bad glob", []string{"b.yaml", "check: {hosts: ['[']}\n"}, []string{"isn't a valid glob"}},
		{"bad YAML", []string{"b.yaml", "groups:\n  - name: A\n   entries: [\n"}, []string{"b.yaml:", "not valid YAML"}},
		{"a missing file", nil, []string{"no such file"}},
		{"an icon that isn't there", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        icon: no-such-icon\n        url: https://a.example.internal\n"},
			[]string{"b.yaml:4:", `icon "no-such-icon" isn't a built-in icon or a file in icons_dir`}},
		{"an icon from another site", []string{"b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        icon: https://cdn.example.com/a.svg\n        url: https://a.example.internal\n"},
			[]string{"b.yaml:4:", "never loads an icon from elsewhere"}},
		{"a group icon that isn't there", []string{"b.yaml", "groups:\n  - name: A\n    icon: nope\n    entries: []\n"},
			[]string{"b.yaml:3:", `group "A": icon "nope"`}},
		{"a missing icons_dir", []string{"b.yaml", "icons_dir: gone\n"}, []string{"b.yaml:1:", "icons_dir: can't read"}},
		{"a file in icons_dir that isn't an icon", []string{"b.yaml", "icons_dir: icons\n", "icons/notes.txt", "hello"},
			[]string{"b.yaml:1:", "notes.txt isn't an icon"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "missing.yaml")
			if tc.files != nil {
				path = write(t, tc.files...)
			}
			d, probs := Load(path)
			if d != nil || len(probs) == 0 {
				t.Fatalf("want problems and no dashboard, got %v / %v", d, probs)
			}
			all := probs.Error()
			for _, w := range tc.want {
				if !strings.Contains(all, w) {
					t.Errorf("want %q in:\n%s", w, all)
				}
			}
		})
	}
}

// every problem is reported, not just the first
func TestLoadReportsEveryProblem(t *testing.T) {
	path := write(t, "b.yaml", "groups:\n  - name: A\n    entries:\n      - name: a\n        url: https://{x}.example.internal\n      - name: b\n        url: ftp://b.example.internal\n")
	_, probs := Load(path)
	if len(probs) < 2 {
		t.Fatalf("want two problems, got:\n%v", probs)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Argo CD": "argo-cd", "ledger-app": "ledger-app", "  Pi-hole  ": "pi-hole", "TrueNAS (ZFS)": "truenas-zfs", "!!!": ""} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

// UAT X.9: the examples the README points people at load cleanly with this code
func TestExamplesLoad(t *testing.T) {
	d, probs := Load("../../examples/config/binnacle.yaml")
	if probs != nil {
		t.Fatalf("examples/config doesn't load:\n%v", probs)
	}
	if len(d.Files) != 2 || len(d.Groups) < 4 || len(d.Entries()) < 10 {
		t.Errorf("examples: %d files, %d groups, %d entries", len(d.Files), len(d.Groups), len(d.Entries()))
	}
}

// an entry is checked through its explicit check:, or its main link when the host matches check.hosts - never with
// check: false, and not when its link (an override, here) is on a host that doesn't match
func TestCheckTarget(t *testing.T) {
	d, probs := Load("testdata/good/binnacle.yaml")
	if probs != nil {
		t.Fatal(probs)
	}
	byName := map[string]Entry{}
	for _, e := range d.Entries() {
		byName[e.Name] = e
	}
	for _, tc := range []struct{ entry, env, want string }{
		{"Deploys", "", "https://deploys.example.internal"},            // the host matches *.example.internal
		{"Status Page", "", ""},                                        // check: false
		{"ledger", "staging", "http://web.ledger-staging.svc/healthz"}, // an explicit check:
		{"ledger", "test", ""},                                         // not one of its environments
		{"pantry", "", "https://pantry.example.internal"},
	} {
		if got := d.CheckTarget(byName[tc.entry], tc.env); got != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.entry, tc.env, got, tc.want)
		}
	}
	if got := byName["ledger"].URL("prod"); got != "https://ledger.example.com" {
		t.Errorf("ledger's prod link is its override: %q", got)
	}
}
