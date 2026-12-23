// Package homer turns a Homer dashboard config (config.yml) into a binnacle config: Homer's groups become groups,
// its items single-link entries and its top links a "Links" group; an item's tag becomes a tag and its keywords
// keywords (searched, never shown - as tags they would crowd the sidebar), its subtitle the description and a logo from the dashboard-icons set the matching built-in icon. What binnacle has no
// place for - Homer's theme, colours, message, Font Awesome icons and logos from other sites - is left out, and each
// thing left out is listed, so nothing goes quietly.
package homer

import (
	"bytes"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/adegoodyer/binnacle/internal/icons"
)

// config is the part of Homer's config.yml that binnacle can use. Anything else is ignored.
type config struct {
	Title    string    `yaml:"title"`
	Subtitle string    `yaml:"subtitle"`
	Footer   any       `yaml:"footer"` // HTML, or false to hide it
	Links    []item    `yaml:"links"`
	Services []service `yaml:"services"`

	Theme   any `yaml:"theme"`
	Colors  any `yaml:"colors"`
	Message any `yaml:"message"`
	Columns any `yaml:"columns"`
}

type service struct {
	Name  string `yaml:"name"`
	Icon  string `yaml:"icon"`
	Items []item `yaml:"items"`
}

type item struct {
	Name     string `yaml:"name"`
	Subtitle string `yaml:"subtitle"`
	URL      string `yaml:"url"`
	Logo     string `yaml:"logo"`
	Icon     string `yaml:"icon"`
	Tag      string `yaml:"tag"`
	Keywords string `yaml:"keywords"`
	Type     string `yaml:"type"`
}

// Result is the binnacle config, as YAML, and what couldn't be carried over.
type Result struct {
	YAML    []byte
	Notes   []string // one line each: what was left out or changed, and why
	Groups  int
	Entries int
}

// dashboardIcons matches a logo from the dashboard-icons set on a CDN: Homer's own docs point there.
var dashboardIcons = regexp.MustCompile(`^https?://cdn\.jsdelivr\.net/gh/(?:walkxcode|homarr-labs)/dashboard-icons(?:@[^/]+)?/(?:png|svg|webp)/([a-z0-9-]+)\.(?:png|svg|webp)$`)

var notTag = regexp.MustCompile(`[^a-z0-9]+`)
var htmlTag = regexp.MustCompile(`<[^>]*>`)

// Convert reads a Homer config. set is the built-in icons, to tell which Homer logos binnacle already has.
func Convert(src []byte, set *icons.Set) (Result, error) {
	var c config
	if err := yaml.Unmarshal(src, &c); err != nil {
		return Result{}, fmt.Errorf("not a Homer config: %w", err)
	}
	if len(c.Services) == 0 && len(c.Links) == 0 {
		return Result{}, fmt.Errorf("not a Homer config: no services and no links")
	}
	r := Result{}
	note := func(format string, args ...any) { r.Notes = append(r.Notes, fmt.Sprintf(format, args...)) }

	root := mapping()
	title := strings.TrimSpace(c.Title)
	if title == "" {
		title = "Homelab"
	}
	add(root, "title", scalar(title))
	if f, ok := c.Footer.(string); ok {
		if text := strings.Join(strings.Fields(htmlTag.ReplaceAllString(f, " ")), " "); text != "" {
			add(root, "footer", scalar(text))
		}
	}
	for name, v := range map[string]any{"theme": c.Theme, "colors": c.Colors, "message": c.Message, "columns": c.Columns} {
		if v != nil {
			note("%s: left out - binnacle's look is set in its Settings, not the config", name)
		}
	}
	if c.Subtitle != "" {
		note("subtitle %q: left out - binnacle has a title and a footer only", c.Subtitle)
	}
	slices.Sort(r.Notes) // the map above is in no order

	used := map[string]bool{}
	groups := seq()
	addGroup := func(name string, items []item, where string) {
		g := mapping()
		add(g, "name", scalar(name))
		entries := seq()
		for i, it := range items {
			at := fmt.Sprintf("%s, item %d", where, i+1)
			if e := r.entry(it, at, name, used, set, note); e != nil {
				entries.Content = append(entries.Content, e)
			}
		}
		if len(entries.Content) == 0 {
			note("%s: left out - none of its items could be carried over", where)
			return
		}
		add(g, "entries", entries)
		groups.Content = append(groups.Content, g)
		r.Groups++
	}
	for i, s := range c.Services {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			name = "Group " + strconv.Itoa(i+1)
		}
		if s.Icon != "" {
			note("group %q: its icon %q left out - binnacle doesn't use Font Awesome", name, s.Icon)
		}
		addGroup(name, s.Items, fmt.Sprintf("group %q", name))
	}
	if len(c.Links) > 0 {
		addGroup("Links", c.Links, "the top links")
	}
	add(root, "groups", groups)

	var b bytes.Buffer
	b.WriteString("# yaml-language-server: $schema=" + schemaURL + "\n")
	b.WriteString("# Imported from a Homer config by binnacle import homer. Check it with binnacle check after each change.\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}); err != nil {
		return Result{}, err
	}
	r.YAML = b.Bytes()
	return r, nil
}

// schemaURL is where editors find the schema - the published copy of schema/binnacle.schema.json, as the
// examples' first line has it.
const schemaURL = "https://raw.githubusercontent.com/adegoodyer/binnacle/master/schema/binnacle.schema.json"

// entry is one Homer item as a binnacle entry, or nil when it can't be one.
func (r *Result) entry(it item, at, group string, used map[string]bool, set *icons.Set, note func(string, ...any)) *yaml.Node {
	name := strings.TrimSpace(it.Name)
	if name == "" {
		note("%s: left out - it has no name", at)
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(it.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		note("%s %q: left out - its url %q isn't an http or https link", at, name, it.URL)
		return nil
	}
	// a name must be unique across the dashboard: a second "Grafana" becomes "Grafana (Cluster)"
	orig := name
	key := strings.ToLower(name)
	if used[key] {
		renamed := name + " (" + group + ")"
		for n := 2; used[strings.ToLower(renamed)]; n++ {
			renamed = name + " (" + group + " " + strconv.Itoa(n) + ")"
		}
		note("%s %q: renamed %q - binnacle needs every name to be different", at, name, renamed)
		name, key = renamed, strings.ToLower(renamed)
	}
	used[key] = true

	e := mapping()
	add(e, "name", scalar(name))
	if d := strings.TrimSpace(it.Subtitle); d != "" {
		add(e, "description", scalar(d))
	}
	urlNode := scalar(u.String())
	ic := iconFor(name, it.Logo, set)
	if ic == "" && orig != name {
		ic = builtinMatch(orig, set) // a renamed entry keeps the icon its own name found
	}
	if ic != "" {
		add(e, "icon", scalar(ic))
	} else if it.Logo != "" && !matched(name, set) {
		urlNode.LineComment = "logo was " + it.Logo + " - put the file in icons_dir"
		note("%s %q: logo %s left out - binnacle never loads icons from other sites; put the file in icons_dir", at, name, it.Logo)
	}
	add(e, "url", urlNode)
	if kw := keywordsFor(it.Keywords); len(kw) > 0 {
		add(e, "keywords", flow(kw))
	}
	if tags := tagsFor(it.Tag); len(tags) > 0 {
		add(e, "tags", flow(tags))
	}
	if it.Icon != "" && it.Logo == "" {
		note("%s %q: icon %q left out - binnacle doesn't use Font Awesome", at, name, it.Icon)
	}
	if it.Type != "" {
		note("%s %q: Homer's %s card left out - binnacle shows it as a plain link", at, name, it.Type)
	}
	r.Entries++
	return e
}

// iconFor is the icon: to write for a Homer logo: a built-in icon's name, when the logo is one from the
// dashboard-icons set that binnacle has and the entry's name wouldn't find it anyway. "" otherwise.
func iconFor(name, logo string, set *icons.Set) string {
	m := dashboardIcons.FindStringSubmatch(logo)
	if m == nil || set == nil {
		return ""
	}
	want := m[1]
	if _, err := set.Find(want, want, ""); err != nil {
		return ""
	}
	if ic, err := set.Find(name, "", ""); err == nil && ic.Src != "" && path.Base(ic.Src) == want+".svg" {
		return "" // the name finds it already
	}
	return want
}

// builtinMatch is the built-in icon a name finds by itself, or "".
func builtinMatch(name string, set *icons.Set) string {
	if set == nil {
		return ""
	}
	ic, err := set.Find(name, "", "")
	if err != nil || !strings.HasPrefix(ic.Src, icons.BuiltinPath) {
		return ""
	}
	return strings.TrimSuffix(path.Base(ic.Src), ".svg")
}

// matched is whether the entry's name finds an icon by itself.
func matched(name string, set *icons.Set) bool {
	if set == nil {
		return false
	}
	ic, err := set.Find(name, "", "")
	return err == nil && ic.Src != ""
}

// tagsFor is an item's tag as binnacle tags: lower case, letters, digits and hyphens, each once.
func tagsFor(tag string) []string {
	var out []string
	for _, w := range words(tag) {
		t := strings.Trim(notTag.ReplaceAllString(strings.ToLower(w), "-"), "-")
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// keywordsFor is an item's keywords, lower case, each once.
func keywordsFor(keywords string) []string {
	var out []string
	for _, w := range words(keywords) {
		if k := strings.ToLower(w); !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == ';' })
}

func flow(items []string) *yaml.Node {
	n := seq()
	n.Style = yaml.FlowStyle
	for _, it := range items {
		n.Content = append(n.Content, scalar(it))
	}
	return n
}

func mapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode} }
func seq() *yaml.Node     { return &yaml.Node{Kind: yaml.SequenceNode} }

func scalar(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: s} }

func add(m *yaml.Node, key string, v *yaml.Node) {
	m.Content = append(m.Content, scalar(key), v)
}
