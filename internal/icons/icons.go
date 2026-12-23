// Package icons finds the icon for an entry: one of the built-in icons (a chosen set from dashboard-icons, embedded
// in web/static/icons) or a file of your own in icons_dir. An entry's name picks the icon unless its icon: field names
// one; when nothing matches, the entry gets a plain glyph - a link, or a document when its URL is one.
//
// Icons are only ever served by binnacle itself, never fetched from another site.
package icons

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/adegoodyer/binnacle/web"
)

// The glyphs an entry gets when no icon matches - also names for icon: to pick one.
const (
	GlyphLink = "link"
	GlyphDoc  = "doc"
)

// MaxLocalSize is the largest file icons_dir may hold - an icon is drawn at 20 pixels.
const MaxLocalSize = 256 * 1024

// Paths the icons are served at.
const (
	BuiltinPath = "/static/icons/"
	LocalPath   = "/icons/"
)

// localExt are the kinds of file icons_dir may hold.
var localExt = map[string]bool{".svg": true, ".png": true, ".webp": true, ".ico": true}

// docExt are the URL endings that make an entry a document rather than a link.
var docExt = map[string]bool{".md": true, ".pdf": true, ".txt": true, ".rst": true, ".adoc": true}

// Icon is what the page draws for an entry: an image, with a version for dark backgrounds when there is one, or a
// glyph.
type Icon struct {
	Src   string // the image's URL; empty when Glyph is set
	Dark  string // the version drawn in the dark theme; empty when the image suits both
	Glyph string // GlyphLink or GlyphDoc
}

// Set is the icons a dashboard can use: the built-in set and the files in its icons_dir.
type Set struct {
	builtin map[string]bool   // names, "-light" versions included
	dir     string            // icons_dir; empty when there is none
	local   map[string]string // name (the file without its extension) and file name -> file name
}

// Open reads the built-in icons from builtin (web.FS when nil) and the files in dir. A file in dir that isn't an
// icon, or is too large, is a problem rather than something left out quietly, so a misnamed upload is noticed.
func Open(builtin fs.FS, dir string) (*Set, []string, error) {
	if builtin == nil {
		builtin = web.FS
	}
	s := &Set{builtin: map[string]bool{}, dir: dir, local: map[string]string{}}
	files, err := fs.Glob(builtin, "static/icons/*.svg")
	if err != nil {
		return nil, nil, err
	}
	for _, f := range files {
		s.builtin[strings.TrimSuffix(path.Base(f), ".svg")] = true
	}
	if dir == "" {
		return s, nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var problems []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") {
			continue // a ConfigMap's ..data and timestamped folders, hidden files
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !localExt[ext] {
			problems = append(problems, fmt.Sprintf("%s isn't an icon - icons_dir holds .svg, .png, .webp and .ico files", name))
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, nil, err
		}
		if info.Size() > MaxLocalSize {
			problems = append(problems, fmt.Sprintf("%s is %d KB, over the %d KB an icon may be", name, info.Size()/1024, MaxLocalSize/1024))
			continue
		}
		s.local[name] = name
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if prev, ok := s.local[stem]; ok && prev != name {
			problems = append(problems, fmt.Sprintf("%s and %s are both called %s - keep one", prev, name, stem))
			continue
		}
		s.local[stem] = name
	}
	sort.Strings(problems)
	return s, problems, nil
}

// Builtin is the names of the built-in icons, without their "-light" versions, in order - for the docs and bn.
func (s *Set) Builtin() []string {
	var out []string
	for n := range s.builtin {
		if !strings.HasSuffix(n, "-light") || !s.builtin[strings.TrimSuffix(n, "-light")] {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// LocalFile is the file in icons_dir served for name, or "" - the server serves nothing else from the folder.
func (s *Set) LocalFile(name string) string {
	if f, ok := s.local[name]; ok && f == name {
		return filepath.Join(s.dir, f)
	}
	return ""
}

// Find is the icon for an entry. pick is its icon: field - empty to match by name. It fails only when pick names an
// icon that isn't there.
func (s *Set) Find(name, pick, url string) (Icon, error) {
	if pick != "" {
		switch {
		case pick == GlyphLink || pick == GlyphDoc:
			return Icon{Glyph: pick}, nil
		case strings.ContainsAny(pick, `/\:`):
			return Icon{}, fmt.Errorf("icon %q is a name or a file in icons_dir, not a path or URL - binnacle never loads an icon from elsewhere", pick)
		}
		if ic, ok := s.lookup(pick); ok {
			return ic, nil
		}
		return Icon{}, fmt.Errorf("icon %q isn't a built-in icon or a file in icons_dir - binnacle icons lists the built-in ones", pick)
	}
	for _, n := range candidates(name) {
		if ic, ok := s.lookup(n); ok {
			return ic, nil
		}
	}
	return Icon{Glyph: glyphFor(url)}, nil
}

// lookup finds name in icons_dir first, so your own file beats the built-in one of the same name.
func (s *Set) lookup(name string) (Icon, bool) {
	if f, ok := s.local[name]; ok {
		ic := Icon{Src: LocalPath + f}
		stem := strings.TrimSuffix(f, filepath.Ext(f))
		if d, ok := s.local[stem+"-light"]; ok {
			ic.Dark = LocalPath + d
		}
		return ic, true
	}
	name = strings.ToLower(strings.TrimSuffix(name, ".svg"))
	if s.builtin[name] {
		ic := Icon{Src: BuiltinPath + name + ".svg"}
		if s.builtin[name+"-light"] {
			ic.Dark = BuiltinPath + name + "-light.svg"
		}
		return ic, true
	}
	return Icon{}, false
}

var notWord = regexp.MustCompile(`[^a-z0-9]+`)

// candidates are the names an entry's icon may be under: "Argo CD" is argo-cd, "Wiki.js" wiki-js or wikijs.
func candidates(name string) []string {
	slug := strings.Trim(notWord.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if slug == "" {
		return nil
	}
	out := []string{slug}
	if joined := strings.ReplaceAll(slug, "-", ""); joined != slug {
		out = append(out, joined)
	}
	return out
}

// glyphFor is the document glyph for a URL that ends in a document's extension, otherwise the link glyph.
func glyphFor(url string) string {
	p := url
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if docExt[strings.ToLower(path.Ext(p))] {
		return GlyphDoc
	}
	return GlyphLink
}
