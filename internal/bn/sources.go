package bn

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/refs"
	"github.com/adegoodyer/binnacle/internal/render"
	"github.com/adegoodyer/binnacle/internal/search"
)

// The tabs, in order.
const (
	tabPages    = iota // a row per page of notes
	tabSections        // a row per section of every note, as the browser's search has
)

// Sources is everything bn searches.
type Sources struct {
	links    []search.Doc
	notes    *refs.Index
	pages    []*refs.File
	all      []row    // every section, in order, for the sections tab with nothing typed
	problems []string // the sources that couldn't be read, for the footer
}

// row is one result.
type row struct {
	rid     string
	label   string
	text    string // what is shown after the label
	url     string // for a link
	where   string
	file    *refs.File // for a note
	section refs.Section
	line    int   // the best line, 0 when none matched
	matches []int // the lines Tab steps through
}

// Load reads the links and the notes, at the same time. What can't be read is a problem to show, not a reason to stop.
func Load(c Config) *Sources {
	s := &Sources{notes: &refs.Index{}}
	read := make([]*refs.Source, len(c.Refs))
	problems := make([]string, len(c.Refs)+1)
	var wg sync.WaitGroup
	if c.Dashboard != "" {
		wg.Go(func() {
			if _, err := os.Stat(c.Dashboard); err != nil {
				problems[0] = missing("links", c.Dashboard, err)
				return
			}
			d, probs := dashboard.Load(c.Dashboard)
			if probs != nil {
				problems[0] = fmt.Sprintf("links: %d problem(s) in %s - binnacle check lists them", len(probs), c.Dashboard)
				return
			}
			s.links = search.Index(d)
		})
	}
	for i, r := range c.Refs {
		wg.Go(func() {
			src, err := refs.Read(r.source())
			if err != nil {
				problems[i+1] = missing(r.Name, r.Path, err)
				return
			}
			read[i] = src
		})
	}
	wg.Wait()
	for _, src := range read {
		if src == nil {
			continue
		}
		s.notes.Sources = append(s.notes.Sources, src)
		s.pages = append(s.pages, src.Pages()...)
		for _, f := range src.Files {
			for _, sec := range f.Sections {
				s.all = append(s.all, s.section(search.Ref{RID: rid(f, sec), File: f, Section: sec}))
			}
		}
	}
	s.problems = slices.DeleteFunc(problems, func(p string) bool { return p == "" })
	return s
}

func missing(name, at string, err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return name + " not found: " + at
	}
	return name + " not read: " + err.Error()
}

func rid(f *refs.File, sec refs.Section) string {
	return "ref:" + f.Source + "/" + f.Path + "#" + sec.Heading
}

// source is the folder a note is in.
func (s *Sources) source(f *refs.File) *refs.Source {
	for _, src := range s.notes.Sources {
		if src.Name == f.Source {
			return src
		}
	}
	return nil
}

// name is a note as a list shows it: its path without .md, and for a page without the part of the name every page has -
// "git" for cheatsheet-git.md when the pages are cheatsheet-*.md.
func (s *Sources) name(f *refs.File) string {
	n := strings.TrimSuffix(f.Path, path.Ext(f.Path))
	if src := s.source(f); f.Page && src != nil {
		if before, _, ok := strings.Cut(src.RefSource.Pages, "*"); ok {
			if short := strings.TrimPrefix(n, before); short != "" {
				return short
			}
		}
	}
	return n
}

// find is the rows for a query on a tab, and why a kind of result can't be found.
func (s *Sources) find(tab int, query string, usage map[string]search.Usage, now time.Time) ([]row, string) {
	q, kind := search.Prefix(query)
	if kind == "pads" {
		return nil, "bn searches links and notes - the pads are in the browser"
	}
	if kind == "beacons" {
		return nil, "bn searches links and notes - the beacons are in the browser"
	}
	if !search.Looking(q) {
		return s.browse(tab, kind, usage), ""
	}
	var out []row
	if kind != "refs" {
		for _, l := range search.Search(s.links, q, usage, now, search.MaxResults) {
			out = append(out, linkRow(l.Doc))
		}
	}
	// one letter would match nearly every note
	if kind == "links" || kind == "" && utf8.RuneCountInString(strings.TrimSpace(q)) < 2 {
		return out, ""
	}
	if tab == tabPages {
		for _, r := range search.Pages(s.pages, q, usage, now, 0) {
			out = append(out, s.page(r))
		}
		return out, ""
	}
	for _, r := range search.Refs(s.notes, q, usage, now, search.MaxResults) {
		out = append(out, s.section(r))
	}
	return out, ""
}

// browse is the list with nothing typed: what was used, the last first, then everything else in order.
func (s *Sources) browse(tab int, kind string, usage map[string]search.Usage) []row {
	var rows []row
	if kind != "links" {
		if tab == tabPages {
			for _, r := range search.Pages(s.pages, "", nil, time.Time{}, 0) {
				rows = append(rows, s.page(r))
			}
		} else {
			rows = append(rows, s.all...)
		}
	}
	if kind != "refs" {
		for _, l := range s.links {
			rows = append(rows, linkRow(l))
		}
	}
	slices.SortStableFunc(rows, func(a, b row) int { return usage[b.rid].Last.Compare(usage[a.rid].Last) })
	return rows
}

func linkRow(d search.Doc) row {
	return row{rid: d.RID, label: strings.Join(d.Label, " · "), text: d.Where, url: d.URL, where: d.Where}
}

func (s *Sources) page(r search.Ref) row {
	out := row{rid: r.RID, label: s.name(r.File), file: r.File, section: r.Section, line: r.Line, matches: r.Matches, text: r.Text}
	if out.text == "" {
		var heads []string
		for _, sec := range r.File.Sections {
			if sec.Level > 1 {
				heads = append(heads, sec.Heading)
			}
		}
		out.text = strings.Join(heads, " · ")
	}
	return out
}

func (s *Sources) section(r search.Ref) row {
	out := row{rid: r.RID, label: s.name(r.File), file: r.File, section: r.Section, line: r.Line, matches: r.Matches, text: r.Text}
	if h := r.Section.Heading; h != "" && h != r.File.Title {
		out.label += " › " + h
	}
	for i := r.Section.Start; out.text == "" && i < r.Section.End; i++ {
		if t := strings.TrimSpace(r.File.Lines[i]); r.File.Code[i] || !strings.HasPrefix(t, "```") && !strings.HasPrefix(t, "~~~") {
			out.text = t
		}
	}
	return out
}

// PageNamed is the page to open straight away for one word: the one with exactly that name, or the only one with the
// word in its name.
func (s *Sources) PageNamed(word string) *refs.File {
	word = strings.ToLower(word)
	var found []*refs.File
	for _, f := range s.pages {
		n := strings.ToLower(s.name(f))
		if n == word {
			return f
		}
		if strings.Contains(n, word) {
			found = append(found, f)
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return nil
}

// selected is a note's line that Enter opens and Ctrl-C copies: a match, or the row's first command when nothing is
// typed. It is 0 when there is neither.
func (r row) selected(match int) int {
	if r.file == nil {
		return 0
	}
	if match >= 0 && match < len(r.matches) {
		return r.matches[match]
	}
	if r.line > 0 {
		return r.line
	}
	for i := r.section.Start - 1; i < r.section.End; i++ {
		if t := strings.TrimSpace(r.file.Lines[i]); r.file.Code[i] && t != "" && !strings.HasPrefix(t, "#") {
			return i + 1
		}
	}
	return 0
}

// copied is what Ctrl-C copies: a link's address, or the selected line as the browser's copy button has it.
func (r row) copied(match int) string {
	if r.file == nil {
		return r.url
	}
	if l := r.selected(match); l > 0 {
		return render.Copy(r.file, l)
	}
	return ""
}

// best is which match the row starts on.
func (r row) best() int { return max(0, slices.Index(r.matches, r.line)) }
