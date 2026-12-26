// Package dashboard loads and checks a binnacle config: the YAML file (and the files it includes) that holds the
// dashboard's groups of entries, environment sets, status checks, search and note sources.
//
// Load checks each file against the JSON Schema (schema/binnacle.schema.json) for its structure, then checks what a
// schema can't: placeholders, duplicate names and keys, environment sets, links that aren't http(s), includes. Every
// problem names its file and line, and Load reports all of them, not just the first.
package dashboard

import (
	"fmt"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/icons"
)

// Dashboard is a loaded config.
type Dashboard struct {
	Title     string
	Subtitle  string
	LinkWords bool // page_links: words - the top bar names the notes and the pads where there is room
	Footer    string
	Privacy   []string // the deployment's paragraphs for /privacy
	EnvSets   map[string][]string
	Check     CheckSettings
	WebSearch string // a URL with {q}; empty = web search off
	Refs      []RefSource
	Groups    []Group
	Files     []string   // the main file first, then its includes
	Icons     *icons.Set // the built-in icons and icons_dir's files
}

// CheckSettings are the status checks' settings.
type CheckSettings struct {
	Hosts    []string // host globs checked by default
	Interval time.Duration
	Timeout  time.Duration
}

// RefSource is a folder of markdown notes.
type RefSource struct {
	Name  string `yaml:"name"`
	Path  string `yaml:"path"`
	Pages string `yaml:"pages"`
	Edit  string `yaml:"edit"`
}

// Group is a section of the page. A group named in two files is one group, in the order first seen.
type Group struct {
	Name    string
	Icon    string      // as written; empty = no icon
	Image   *icons.Icon // what icon: found; nil when the group has none
	Entries []Entry
}

// Entry is a link, or an app with a link per environment.
type Entry struct {
	ID          string // the name as a slug - the key for usage history and status
	Name        string
	Description string
	Icon        string     // as written; empty = matched by name
	Image       icons.Icon // the icon found - an image or a glyph
	Envs        []string   // empty = a single link
	Rows        []Row      // "open" first, then the entry's rows in the order written
	Links       []Link     // not per environment, in the order written
	Keys        []string
	Keywords    []string // searched, never shown
	Tags        []string
	Search      string        // a URL with {q} for search hand-off
	Check       string        // an explicit check URL pattern; empty = the default for the host
	NoCheck     bool          // check: false
	Version     VersionSource // where the running version is read from; its URL is a pattern, "" = not shown
	File        string
	Line        int
}

// Row is one kind of link across an entry's environments.
type Row struct {
	Kind string            // "open", "admin", "database" ...
	URLs map[string]string // env -> URL; a single link's env is ""
}

// Link is a link that isn't per environment.
type Link struct {
	Name, URL string
}

// CheckURL is the URL to check for env: the explicit check pattern with {env} filled in, or "" when there is none.
func (e Entry) CheckURL(env string) string {
	if e.Check == "" || e.NoCheck {
		return ""
	}
	return strings.ReplaceAll(e.Check, "{env}", env)
}

// VersionSource is where a running version is read from: a URL that answers with JSON, and the path of the field
// that holds it, such as data.version. No field means release or version.
type VersionSource struct {
	URL   string `yaml:"url"`
	Field string `yaml:"field"`
}

// VersionSource is where env's running version is read from, with no URL when the entry doesn't have it.
func (e Entry) VersionSource(env string) VersionSource {
	if e.Version.URL == "" || e.URL(env) == "" {
		return VersionSource{}
	}
	return VersionSource{URL: strings.ReplaceAll(e.Version.URL, "{env}", env), Field: e.Version.Field}
}

// Entries is every entry, in page order.
func (d *Dashboard) Entries() []Entry {
	var out []Entry
	for _, g := range d.Groups {
		out = append(out, g.Entries...)
	}
	return out
}

// Problem is one thing wrong with a config, at a file and line (0 when it is about the whole file).
type Problem struct {
	File string
	Line int
	Msg  string
}

func (p Problem) String() string {
	if p.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Msg)
	}
	return p.File + ": " + p.Msg
}

// Problems is every problem a load found.
type Problems []Problem

func (ps Problems) Error() string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = p.String()
	}
	return strings.Join(lines, "\n")
}
