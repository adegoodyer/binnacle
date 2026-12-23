package homer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/icons"
)

func builtin(t *testing.T) *icons.Set {
	t.Helper()
	set, _, err := icons.Open(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func load(t *testing.T, y []byte) *dashboard.Dashboard {
	t.Helper()
	p := filepath.Join(t.TempDir(), "binnacle.yaml")
	if err := os.WriteFile(p, y, 0o600); err != nil {
		t.Fatal(err)
	}
	d, probs := dashboard.Load(p)
	if probs != nil {
		t.Fatalf("the import doesn't load:\n%v\n---\n%s", probs, y)
	}
	return d
}

// UAT 1.24: the example Homer config becomes YAML that binnacle check accepts - groups to groups, items to
// single-link entries, the top links to a "Links" group, tags to tags and keywords to keywords
func TestConvertExample(t *testing.T) {
	src, err := os.ReadFile("../../examples/homer/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(src, builtin(t))
	if err != nil {
		t.Fatal(err)
	}
	d := load(t, res.YAML)
	if d.Title != "Example Lab" || d.Footer != "Example Lab · source" {
		t.Errorf("title and footer: %q %q", d.Title, d.Footer)
	}
	var names []string
	for _, g := range d.Groups {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "Platform,Apps,Links" || res.Groups != 3 || res.Entries != 8 {
		t.Fatalf("groups %v, counts %d/%d", names, res.Groups, res.Entries)
	}
	byName := map[string]dashboard.Entry{}
	for _, e := range d.Entries() {
		if len(e.Envs) != 0 {
			t.Errorf("%s: an imported entry is a single link", e.Name)
		}
		byName[e.Name] = e
	}
	argo := byName["Argo CD"]
	if strings.Join(argo.Tags, ",") != "gitops" || strings.Join(argo.Keywords, ",") != "deploy,cd,sync" || argo.Description != "GitOps deployments" || argo.Icon != "" || argo.Image.Src != "/static/icons/argo-cd.svg" {
		t.Errorf("Argo CD - the tag as a tag, keywords as keywords, its name finds its icon: %+v", argo)
	}
	if img := byName["Images"]; img.Icon != "harbor" || img.URL("") != "https://registry.example.internal" {
		t.Errorf("Images - a dashboard-icons logo becomes icon: %+v", img)
	}
	if g := byName["Grafana (Apps)"]; g.Icon != "grafana" {
		t.Errorf("a renamed entry keeps its icon: %+v", g)
	}
	if _, ok := byName["Lab notes"]; !ok || len(d.Groups[2].Entries) != 2 {
		t.Errorf("the top links: %+v", d.Groups[2])
	}
	for _, gone := range []string{"Old wiki", ""} {
		if _, ok := byName[gone]; ok {
			t.Errorf("%q should be left out", gone)
		}
	}
	if !strings.Contains(string(res.YAML), "# logo was https://ledger.example.internal/icon.png - put the file in icons_dir") {
		t.Error("a logo from another site isn't noted beside its entry")
	}
	notes := strings.Join(res.Notes, "\n")
	for _, want := range []string{
		`theme: left out`, `message: left out`, `subtitle "Everything in one place": left out`,
		`its icon "fas fa-cloud" left out`, `Homer's Ping card left out`,
		`"Grafana": renamed "Grafana (Apps)"`, `"Old wiki": left out - its url "#" isn't an http or https link`,
		`item 4: left out - it has no name`, `logo https://ledger.example.internal/icon.png left out`,
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q:\n%s", want, notes)
		}
	}
}

func TestConvertRefuses(t *testing.T) {
	for _, src := range []string{"title: x\n", "services: [\n", "- a\n- b\n"} {
		if _, err := Convert([]byte(src), nil); err == nil || !strings.Contains(err.Error(), "not a Homer config") {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestTagsAndKeywords(t *testing.T) {
	if got := strings.Join(tagsFor("Home_Lab Media"), ","); got != "home-lab,media" {
		t.Errorf("tagsFor: %s", got)
	}
	if got := strings.Join(keywordsFor("Movies TV, tv; 4K  plex.tv"), ","); got != "movies,tv,4k,plex.tv" {
		t.Errorf("keywordsFor: %s", got)
	}
}

func TestDashboardIconLogos(t *testing.T) {
	set := builtin(t)
	for logo, want := range map[string]string{
		"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/harbor.png":        "harbor",
		"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/svg/harbor.svg":          "harbor",
		"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons@main/webp/harbor.webp": "harbor",
		"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/no-such-icon.png":  "", // not in the built-in set
		"https://example.com/harbor.png":                                                "", // another site
	} {
		if got := iconFor("Images", logo, set); got != want {
			t.Errorf("%s: %q, want %q", logo, got, want)
		}
	}
	if got := iconFor("Harbor", "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/harbor.png", set); got != "" {
		t.Errorf("the name finds harbor already, so no icon: is written, got %q", got)
	}
}
