package dashboard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"gopkg.in/yaml.v3"

	"github.com/adegoodyer/binnacle/internal/icons"
	"github.com/adegoodyer/binnacle/schema"
)

// maxFile caps each config file - a dashboard is a few kilobytes; anything near this is a mistake.
const maxFile = 1 << 20

// Load reads the config at path and every file it includes. It returns the dashboard only when there are no
// problems; otherwise every problem found, sorted by file and line.
func Load(path string) (*Dashboard, Problems) {
	l := &loader{seen: map[string]bool{}}
	d := l.load(path)
	if len(l.problems) > 0 {
		sort.SliceStable(l.problems, func(i, j int) bool {
			a, b := l.problems[i], l.problems[j]
			if a.File != b.File {
				return a.File < b.File
			}
			return a.Line < b.Line
		})
		return nil, l.problems
	}
	return d, nil
}

type loader struct {
	problems Problems
	seen     map[string]bool // files read, cleaned - an include of one twice is a problem
}

func (l *loader) add(file string, line int, format string, args ...any) {
	l.problems = append(l.problems, Problem{File: file, Line: line, Msg: fmt.Sprintf(format, args...)})
}

// the files as written: the schema has checked their shape, so decoding them can only fail on a type the
// schema didn't catch
type rawFile struct {
	Title    string              `yaml:"title"`
	Subtitle string              `yaml:"subtitle"`
	Links    string              `yaml:"page_links"`
	Footer   string              `yaml:"footer"`
	IconsDir string              `yaml:"icons_dir"`
	Privacy  string              `yaml:"privacy"`
	Envs     map[string][]string `yaml:"envs"`
	Check    struct {
		Hosts    []string `yaml:"hosts"`
		Interval string   `yaml:"interval"`
		Timeout  string   `yaml:"timeout"`
	} `yaml:"check"`
	Search struct {
		Web string `yaml:"web"`
	} `yaml:"search"`
	Sources struct {
		Refs []RefSource `yaml:"refs"`
	} `yaml:"sources"`
	Include []string   `yaml:"include"`
	Groups  []rawGroup `yaml:"groups"`
}

type rawGroup struct {
	Name    string     `yaml:"name"`
	Icon    string     `yaml:"icon"`
	Entries []rawEntry `yaml:"entries"`
}

type rawEntry struct {
	Name        string       `yaml:"name"`
	Description string       `yaml:"description"`
	Icon        string       `yaml:"icon"`
	URL         string       `yaml:"url"`
	Envs        envsField    `yaml:"envs"`
	Override    pairs        `yaml:"override"`
	Rows        pairs        `yaml:"rows"`
	Links       pairs        `yaml:"links"`
	Keys        []string     `yaml:"keys"`
	Keywords    []string     `yaml:"keywords"`
	Tags        []string     `yaml:"tags"`
	Search      string       `yaml:"search"`
	Check       checkField   `yaml:"check"`
	Version     versionField `yaml:"version"`
}

// envsField is a set's name or a list of environments.
type envsField struct {
	Set  string
	List []string
}

func (f *envsField) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return n.Decode(&f.Set)
	}
	return n.Decode(&f.List)
}

// checkField is a URL or false.
type checkField struct {
	URL string
	Off bool
}

func (f *checkField) UnmarshalYAML(n *yaml.Node) error {
	if n.Tag == "!!bool" {
		f.Off = true
		return nil
	}
	return n.Decode(&f.URL)
}

// versionField is a URL, or a URL and the field that holds the version.
type versionField VersionSource

func (f *versionField) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return n.Decode(&f.URL)
	}
	return n.Decode((*VersionSource)(f))
}

// pairs is a mapping in the order written - rows and links show in that order.
type pairs []Link

func (p *pairs) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("want a mapping")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		var v string
		if err := n.Content[i+1].Decode(&v); err != nil {
			return err
		}
		*p = append(*p, Link{Name: n.Content[i].Value, URL: v})
	}
	return nil
}

func (l *loader) load(path string) *Dashboard {
	doc, raw := l.read(path, schema.URL)
	if doc == nil {
		return nil
	}
	d := &Dashboard{
		Title:     raw.Title,
		Subtitle:  raw.Subtitle,
		LinkWords: raw.Links == "words",
		Footer:    raw.Footer,
		Privacy:   paragraphs(raw.Privacy),
		EnvSets:   raw.Envs,
		WebSearch: raw.Search.Web,
		Refs:      raw.Sources.Refs,
		Files:     []string{path},
	}
	if d.Title == "" {
		d.Title = "binnacle"
	}
	l.settings(d, path, doc, raw)
	l.icons(d, path, doc, raw.IconsDir)

	v := newValidator(l, d)
	v.groups(path, doc, raw.Groups)
	for i, inc := range raw.Include {
		line := lineOf(doc, "include", strconv.Itoa(i))
		ip := inc
		if !filepath.IsAbs(ip) {
			ip = filepath.Join(filepath.Dir(path), inc)
		}
		if l.seen[filepath.Clean(ip)] {
			l.add(path, line, "%s is included twice (or is this file)", inc)
			continue
		}
		idoc, iraw := l.read(ip, schema.IncludeURL)
		if idoc == nil {
			if !l.reported(ip) {
				l.add(path, line, "can't include %s", inc)
			}
			continue
		}
		d.Files = append(d.Files, ip)
		v.groups(ip, idoc, iraw.Groups)
	}
	d.Groups = v.merged()
	return d
}

// reported is whether a problem already names file - a missing include is reported where it is named.
func (l *loader) reported(file string) bool {
	for _, p := range l.problems {
		if p.File == file {
			return true
		}
	}
	return false
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

// read parses one file and checks it against the schema definition at url. A nil document means it couldn't be
// used; the problems say why.
func (l *loader) read(path, url string) (*yaml.Node, *rawFile) {
	l.seen[filepath.Clean(path)] = true
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			l.add(path, 0, "no such file")
		} else {
			l.add(path, 0, "can't read it: %v", err)
		}
		return nil, nil
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		l.add(path, 0, "can't read it: %v", err)
		return nil, nil
	}
	if len(b) > maxFile {
		l.add(path, 0, "larger than %d bytes", maxFile)
		return nil, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		line := 0
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		l.add(path, line, "not valid YAML: %s", strings.TrimPrefix(yamlLine.ReplaceAllString(err.Error(), ""), "yaml: "))
		return nil, nil
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	if root.Kind == 0 { // an empty file
		root = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Line: 1}
	}
	valid := l.validate(path, url, root)
	// decoded even when the schema found problems, so the checks below report theirs too: unknown fields are
	// skipped, and a value of the wrong type (already reported) leaves the rest filled in
	var raw rawFile
	if err := root.Decode(&raw); err != nil {
		var te *yaml.TypeError
		if !errors.As(err, &te) {
			l.add(path, 0, "%v", err)
			return nil, nil
		}
		if valid {
			l.add(path, 0, "%v", err)
		}
	}
	return root, &raw
}

var (
	compileOnce sync.Once
	mainSchema  *jsonschema.Schema
	incSchema   *jsonschema.Schema
	compileErr  error
)

func compiled() (*jsonschema.Schema, *jsonschema.Schema, error) {
	compileOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.JSON))
		if err != nil {
			compileErr = err
			return
		}
		c := jsonschema.NewCompiler()
		if compileErr = c.AddResource(schema.URL, doc); compileErr != nil {
			return
		}
		if mainSchema, compileErr = c.Compile(schema.URL); compileErr != nil {
			return
		}
		incSchema, compileErr = c.Compile(schema.IncludeURL)
	})
	return mainSchema, incSchema, compileErr
}

// validate checks a parsed file against the schema, reporting each error at the line of the value it is about.
func (l *loader) validate(path, url string, root *yaml.Node) bool {
	m, inc, err := compiled()
	if err != nil {
		l.add(path, 0, "the built-in schema doesn't compile: %v", err)
		return false
	}
	s := m
	if url == schema.IncludeURL {
		s = inc
	}
	var v any
	if err := root.Decode(&v); err != nil {
		l.add(path, 0, "%v", err)
		return false
	}
	// through JSON, so numbers and maps are the types the validator expects
	j, err := json.Marshal(v)
	if err != nil {
		l.add(path, 0, "%v", err)
		return false
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(j))
	if err != nil {
		l.add(path, 0, "%v", err)
		return false
	}
	verr := s.Validate(inst)
	if verr == nil {
		return true
	}
	var ve *jsonschema.ValidationError
	if !errors.As(verr, &ve) {
		l.add(path, 0, "%v", verr)
		return false
	}
	for _, c := range causes(ve) {
		msg := c.msg
		if len(c.path) > 0 {
			msg = strings.Join(c.path, ".") + ": " + msg
		}
		line := lineOf(root, c.path...)
		// an unknown field: point at the field itself, not the object it is in
		if m := extraProp.FindStringSubmatch(c.msg); m != nil {
			line = lineOf(root, append(slices.Clone(c.path), m[1])...)
		}
		l.add(path, line, "%s", msg)
	}
	return false
}

type cause struct {
	path []string
	msg  string
}

var (
	printer   = message.NewPrinter(language.English)
	gotWant   = regexp.MustCompile(`^got (\S+), want (.+)$`)
	extraProp = regexp.MustCompile(`^additional properties '([^']+)'`)
)

// causes flattens a validation error to its innermost causes - the ones that say what is wrong - one per place.
// A oneOf's branches each say "got X, want Y"; those become one "got X, want Y or Z".
func causes(ve *jsonschema.ValidationError) []cause {
	byPlace := map[string][]string{}
	var order []string
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			key := strings.Join(e.InstanceLocation, "\x00")
			if _, ok := byPlace[key]; !ok {
				order = append(order, key)
			}
			msg := e.ErrorKind.LocalizedString(printer)
			if !slices.Contains(byPlace[key], msg) {
				byPlace[key] = append(byPlace[key], msg)
			}
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	out := make([]cause, 0, len(order))
	for _, key := range order {
		var path []string
		if key != "" {
			path = strings.Split(key, "\x00")
		}
		msgs := byPlace[key]
		got, wants := "", []string{}
		for _, m := range msgs {
			mm := gotWant.FindStringSubmatch(m)
			if mm == nil || (got != "" && mm[1] != got) {
				got = ""
				break
			}
			got = mm[1]
			wants = append(wants, mm[2])
		}
		msg := strings.Join(msgs, "; ")
		if got != "" && len(wants) > 1 {
			msg = "got " + got + ", want " + strings.Join(wants, " or ")
		}
		out = append(out, cause{path: path, msg: msg})
	}
	return out
}

// lineOf follows a path of keys and indexes from node and returns the line of the deepest key or item it reaches -
// for a mapping value, the line of its key.
func lineOf(node *yaml.Node, path ...string) int {
	line := node.Line
	for _, p := range path {
		var next *yaml.Node
		switch node.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(node.Content); i += 2 {
				if node.Content[i].Value == p {
					line, next = node.Content[i].Line, node.Content[i+1]
					break
				}
			}
		case yaml.SequenceNode:
			if i, err := strconv.Atoi(p); err == nil && i >= 0 && i < len(node.Content) {
				next = node.Content[i]
				line = next.Line
			}
		}
		if next == nil {
			return line
		}
		node = next
	}
	return line
}

// settings checks and copies the top-level settings.
func (l *loader) settings(d *Dashboard, path string, doc *yaml.Node, raw *rawFile) {
	d.Check.Hosts = raw.Check.Hosts
	for i, h := range raw.Check.Hosts {
		if _, err := filepath.Match(h, "x"); err != nil {
			l.add(path, lineOf(doc, "check", "hosts", strconv.Itoa(i)), "check.hosts: %q isn't a valid glob", h)
		}
	}
	d.Check.Interval = l.duration(path, doc, "interval", raw.Check.Interval, 30*time.Second)
	d.Check.Timeout = l.duration(path, doc, "timeout", raw.Check.Timeout, 3*time.Second)
	if d.Check.Interval < 5*time.Second {
		l.add(path, lineOf(doc, "check", "interval"), "check.interval: at least 5s - more often would only load the services")
	}
	if d.Check.Timeout > d.Check.Interval {
		l.add(path, lineOf(doc, "check", "timeout"), "check.timeout: longer than check.interval")
	}
	if d.WebSearch != "" {
		l.template(path, lineOf(doc, "search", "web"), "search.web", d.WebSearch, "q", true)
	}
	names := map[string]bool{}
	for i, r := range d.Refs {
		line := lineOf(doc, "sources", "refs", strconv.Itoa(i))
		if names[r.Name] {
			l.add(path, line, "sources.refs: the name %q is used twice", r.Name)
		}
		names[r.Name] = true
		if r.Pages != "" {
			if _, err := filepath.Match(r.Pages, "x"); err != nil {
				l.add(path, line, "sources.refs.%s.pages: %q isn't a valid glob", r.Name, r.Pages)
			}
		}
		if r.Edit != "" {
			l.template(path, line, "sources.refs."+r.Name+".edit", r.Edit, "path", true)
		}
	}
}

// paragraphs splits text on blank lines, joining each paragraph's lines with spaces.
func paragraphs(text string) []string {
	var out []string
	for _, p := range regexp.MustCompile(`\n\s*\n`).Split(strings.TrimSpace(text), -1) {
		if p = strings.Join(strings.Fields(p), " "); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// icons opens the built-in icons and icons_dir, which is relative to the config file. A folder that can't be read is
// a problem, and the dashboard is checked against the built-in icons alone, so every other problem is still found.
func (l *loader) icons(d *Dashboard, path string, doc *yaml.Node, dir string) {
	if dir != "" && !filepath.IsAbs(dir) {
		dir = filepath.Join(filepath.Dir(path), dir)
	}
	line := lineOf(doc, "icons_dir")
	set, probs, err := icons.Open(nil, dir)
	if err != nil {
		l.add(path, line, "icons_dir: can't read %s: %v", dir, err)
		set, _, err = icons.Open(nil, "")
		if err != nil {
			l.add(path, 0, "the built-in icons: %v", err)
			return
		}
	}
	for _, p := range probs {
		l.add(path, line, "icons_dir: %s", p)
	}
	d.Icons = set
}

func (l *loader) duration(path string, doc *yaml.Node, key, s string, def time.Duration) time.Duration {
	if s == "" {
		return def
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		l.add(path, lineOf(doc, "check", key), "check.%s: %v", key, err)
		return def
	}
	return v
}
