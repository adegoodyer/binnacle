// Package refs reads folders of markdown notes into an index of pages and sections - one section per heading - and
// builds it again when a folder changes.
package refs

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

// maxFile is the largest note read. A bigger one is an export or a log rather than a note.
const maxFile = 1 << 20

// Index is every source's notes at one moment. It is never changed: a change to the notes makes a new one, so a
// search that has started finishes on the index it started with.
type Index struct {
	Sources []*Source
}

// Source is one folder of notes.
type Source struct {
	dashboard.RefSource
	Root      string // the folder with its links followed - git-sync's checkout of one commit
	Commit    string // the commit checked out; empty when the folder isn't a git checkout
	IndexedAt time.Time
	Files     []*File // sorted by path
	Skipped   int     // files too big or not readable
	print     string  // what the folder looked like, to tell when it changes
}

// File is one markdown file.
type File struct {
	Source   string
	Path     string // relative to the source, with forward slashes
	Title    string // the first top-level heading, or the file's name
	Page     bool   // whether it matches the source's pages: pattern
	Lines    []string
	Low      []string // Lines in lower case, for searching
	LowTitle string
	LowPath  string
	low      string // the same as one string, which is much quicker to look through
	at       []int  // where each line starts in low, and the end
	Code     []bool // whether each line is inside a fenced code block
	Sections []Section
}

// Section is a heading and the lines under it, up to the next heading of any level.
type Section struct {
	Heading    string // empty for the text before a file's first heading
	LowHeading string // Heading in lower case
	Level      int    // 1 to 6; 0 for the text before the first heading
	Start, End int    // the lines, counted from 1, both included
}

// LowText is the lines from one index up to but not including another, in lower case, as one string.
func (f *File) LowText(from, to int) string {
	if from >= to {
		return ""
	}
	return f.low[f.at[from] : f.at[to]-1]
}

// File is the note at a path, nil when there is none.
func (s *Source) File(p string) *File {
	i := sort.Search(len(s.Files), func(i int) bool { return s.Files[i].Path >= p })
	if i < len(s.Files) && s.Files[i].Path == p {
		return s.Files[i]
	}
	return nil
}

// Pages are the source's files to list as pages.
func (s *Source) Pages() []*File {
	var out []*File
	for _, f := range s.Files {
		if f.Page {
			out = append(out, f)
		}
	}
	return out
}

// Read indexes one source.
func Read(rs dashboard.RefSource) (*Source, error) {
	root, err := filepath.EvalSymlinks(rs.Path)
	if err != nil {
		return nil, err
	}
	s := &Source{RefSource: rs, Root: root, Commit: commit(root), IndexedAt: time.Now()}
	files, print, err := list(root)
	if err != nil {
		return nil, err
	}
	s.print = print
	for _, p := range files {
		b, err := readFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			s.Skipped++
			continue
		}
		f := parse(p, string(b))
		f.Source = rs.Name
		f.Page = isPage(rs.Pages, p)
		s.Files = append(s.Files, f)
	}
	return s, nil
}

func readFile(name string) ([]byte, error) {
	st, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxFile {
		return nil, fmt.Errorf("over %d KB", maxFile>>10)
	}
	return os.ReadFile(name)
}

// isPage matches the pattern against the path from the source's folder, so "cheatsheet-*.md" means the top folder's
// files only. With no pattern every file is a page.
func isPage(pattern, p string) bool {
	if pattern == "" {
		return true
	}
	ok, _ := path.Match(pattern, p)
	return ok
}

// list finds the markdown files under root and describes them in one string that changes when any of them does.
// Hidden folders are left out, and links aren't followed, so a note can't bring in a file from outside the folder.
func list(root string) ([]string, string, error) {
	var files []string
	var print strings.Builder
	print.WriteString(root)
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil // a folder that can't be read leaves out its own notes, not everyone's
		}
		if p != root && strings.HasPrefix(e.Name(), ".") {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || !strings.EqualFold(filepath.Ext(p), ".md") {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		files = append(files, rel)
		fmt.Fprintf(&print, "\n%s %d %d", rel, info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	sort.Strings(files)
	return files, print.String(), nil
}

var (
	heading    = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	headingURL = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	hash       = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Parse reads one markdown text that isn't in a folder of notes, such as a scratch pad.
func Parse(name, text string) *File { return parse(name, text) }

// parse splits a file into sections at its # headings. A # inside a code block is a comment, not a heading.
func parse(p, text string) *File {
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	low := strings.ToLower(strings.TrimSuffix(text, "\n"))
	f := &File{Path: p, Lines: lines, Low: strings.Split(low, "\n"), low: low, Code: make([]bool, len(lines))}
	for i, n := 0, 0; i <= len(f.Low); i++ {
		f.at = append(f.at, n)
		if i < len(f.Low) {
			n += len(f.Low[i]) + 1
		}
	}
	cur := Section{Start: 1}
	end := func(last int) {
		// the text before the first heading is a section only when there is some
		if cur.Level == 0 && strings.TrimSpace(strings.Join(lines[:last], "")) == "" {
			return
		}
		cur.End = last
		f.Sections = append(f.Sections, cur)
	}
	fence := ""
	for i, l := range lines {
		if mark, rest := fenceMark(l); mark != "" {
			switch {
			case fence == "":
				fence = mark
				continue
			case mark[0] == fence[0] && len(mark) >= len(fence) && strings.TrimSpace(rest) == "":
				fence = ""
				continue
			}
		}
		if fence != "" {
			f.Code[i] = true
			continue
		}
		m := heading.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		end(i)
		text := plain(m[2])
		cur = Section{Heading: text, LowHeading: strings.ToLower(text), Level: len(m[1]), Start: i + 1}
		if f.Title == "" && cur.Level == 1 {
			f.Title = text
		}
	}
	end(len(lines))
	if f.Title == "" {
		f.Title = strings.TrimSuffix(path.Base(p), path.Ext(p))
	}
	f.LowTitle, f.LowPath = strings.ToLower(f.Title), strings.ToLower(p)
	return f
}

// fenceMark is a line's ``` or ~~~ and what follows it. A fence in a list is indented, so any indent counts.
func fenceMark(l string) (string, string) {
	t := strings.TrimLeft(l, " \t")
	for _, c := range []string{"`", "~"} {
		n := len(t) - len(strings.TrimLeft(t, c))
		if n >= 3 && (c == "~" || !strings.Contains(t[n:], "`")) {
			return t[:n], t[n:]
		}
	}
	return "", ""
}

// plain is a heading's text without its markdown.
func plain(s string) string {
	s = headingURL.ReplaceAllString(s, "$1")
	return strings.TrimSpace(strings.NewReplacer("`", "", "**", "", "__", "").Replace(s))
}

// commit is the commit checked out at root. git-sync names each checkout's folder after its commit; an ordinary clone
// has a .git folder.
func commit(root string) string {
	if b := filepath.Base(root); hash.MatchString(b) {
		return b
	}
	git := filepath.Join(root, ".git")
	b, err := os.ReadFile(filepath.Join(git, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(b))
	ref, isRef := strings.CutPrefix(head, "ref: ")
	if !isRef {
		if hash.MatchString(head) {
			return head
		}
		return ""
	}
	if !filepath.IsLocal(filepath.FromSlash(ref)) {
		return ""
	}
	if b, err := os.ReadFile(filepath.Join(git, filepath.FromSlash(ref))); err == nil {
		if h := strings.TrimSpace(string(b)); hash.MatchString(h) {
			return h
		}
	}
	packed, _ := os.ReadFile(filepath.Join(git, "packed-refs"))
	for _, l := range strings.Split(string(packed), "\n") {
		if h, name, ok := strings.Cut(l, " "); ok && name == ref && hash.MatchString(h) {
			return h
		}
	}
	return ""
}
