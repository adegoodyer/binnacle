// Package bn is the terminal search: the dashboard's links and folders of notes, read from this machine's own files, so
// it works with no server and no network.
package bn

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

// Config is cli.yaml: where the links and the notes are on this machine.
type Config struct {
	Dashboard string      `yaml:"config"` // the dashboard's binnacle.yaml; empty = no links
	Refs      []RefFolder `yaml:"refs"`
	Web       string      `yaml:"web"`    // the web app's address, which bn --web opens
	Editor    string      `yaml:"editor"` // the command that opens a note, with {path}, {line} and {root}; empty = found
	Theme     string      `yaml:"theme"`  // a chroma style for code; empty = the terminal's own colours
}

// RefFolder is a folder of markdown notes.
type RefFolder struct {
	Name  string `yaml:"name"`
	Path  string `yaml:"path"`
	Pages string `yaml:"pages"` // the files that are pages, such as "cheatsheet-*.md"; empty = every file
}

func (r RefFolder) source() dashboard.RefSource {
	return dashboard.RefSource{Name: r.Name, Path: r.Path, Pages: r.Pages}
}

// example is shown when there is no cli.yaml yet.
const example = `config: ~/homelab/binnacle.yaml   # the dashboard's config, for its links
refs:                             # folders of markdown notes
  - name: notes
    path: ~/notes
    pages: "cheatsheet-*.md"      # the files on the pages tab - leave it out for every file
web: https://binnacle.example.internal   # the dashboard in a browser, which bn --web opens
editor: code {root} --goto {path}:{line}
`

// ConfigPath is where cli.yaml is: BINNACLE_CLI_CONFIG, or binnacle/cli.yaml in the user's config folder. That folder is
// ~/.config on macOS too, where the terminal tools people keep in dotfiles look.
func ConfigPath(getenv func(string) string, home string) string {
	if p := getenv("BINNACLE_CLI_CONFIG"); p != "" {
		return expand(p, home)
	}
	return filepath.Join(xdg(getenv("XDG_CONFIG_HOME"), home, ".config"), "binnacle", "cli.yaml")
}

// UsagePath is where bn keeps how often each result was opened.
func UsagePath(getenv func(string) string, home string) string {
	return filepath.Join(xdg(getenv("XDG_STATE_HOME"), home, ".local", "state"), "binnacle", "usage.json")
}

// xdg is a folder from the environment, which only counts when it is absolute, or its default under home.
func xdg(dir, home string, def ...string) string {
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(append([]string{home}, def...)...)
}

// ReadConfig reads cli.yaml. Paths may start with ~/ and are otherwise relative to the file's folder.
func ReadConfig(path, home string) (Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("there is no %s yet. It says where your links and notes are, for example:\n\n%s", path, example)
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if c.Dashboard == "" && len(c.Refs) == 0 {
		return Config{}, fmt.Errorf("%s names nothing to search - give it config:, refs: or both", path)
	}
	at := func(p string) string {
		if p = expand(p, home); p != "" && !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(path), p)
		}
		return p
	}
	c.Dashboard = at(c.Dashboard)
	var names []string
	for i, r := range c.Refs {
		switch {
		case r.Name == "" || r.Path == "":
			return Config{}, fmt.Errorf("%s: refs number %d needs a name and a path", path, i+1)
		case slices.Contains(names, r.Name):
			return Config{}, fmt.Errorf("%s: two refs are called %q", path, r.Name)
		}
		if _, err := filepath.Match(r.Pages, ""); err != nil {
			return Config{}, fmt.Errorf("%s: refs %q: pages %q isn't a pattern", path, r.Name, r.Pages)
		}
		names = append(names, r.Name)
		c.Refs[i].Path = at(r.Path)
	}
	if c.Web != "" && !isWebAddress(c.Web) {
		return Config{}, fmt.Errorf("%s: web: %q isn't a web address, such as https://binnacle.example.internal", path, c.Web)
	}
	if c.Editor != "" && !strings.Contains(c.Editor, "{path}") {
		return Config{}, fmt.Errorf("%s: editor needs {path}, where the note's file goes", path)
	}
	return c, nil
}

func expand(p, home string) string {
	if p == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return p
}
