package search

import (
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// Ref is a section of a note, or a whole pad, that matched.
type Ref struct {
	RID     string // "ref:notes/git.md#Undo", or "pad:scratch"
	File    *refs.File
	Section refs.Section
	Line    int    // the best line's number, counted from 1; the heading's when no line under it matched
	Text    string // that line
	Matches []int  // every line with as many of the words, the best one included, in order
	Score   float64
}

// Refs ranks the notes' sections for q, by the same rules as Search. Each word may be in the heading, the page's title
// or path, or any line under the heading, so "worktree rebase" finds a rebase in the page about worktrees.
func Refs(ix *refs.Index, q string, usage map[string]Usage, now time.Time, limit int) []Ref {
	terms := parse(q)
	positive := 0
	for _, t := range terms {
		if !t.not {
			positive++
		}
	}
	if positive == 0 {
		return nil
	}
	var files []*refs.File
	for _, src := range ix.Sources {
		files = append(files, src.Files...)
	}
	// the files are shared out between the processors, each keeping its part's order
	parts := make([][]Ref, min(runtime.GOMAXPROCS(0), 1+len(files)/500))
	var wg sync.WaitGroup
	for n := range parts {
		wg.Go(func() {
			for _, f := range files[len(files)*n/len(parts) : len(files)*(n+1)/len(parts)] {
				parts[n] = append(parts[n], matchFile(f, terms, usage, now)...)
			}
		})
	}
	wg.Wait()
	out := slices.Concat(parts...)
	best := func() { sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score }) }
	// finding the best line is the slow part, so only the sections with a chance of being shown get one
	if limit > 0 {
		out = top(out, 4*limit)
	}
	for i := range out {
		r := &out[i]
		bonus := 0.0
		r.RID = r.rid()
		r.Line, r.Matches, bonus = bestLine(r.File, r.Section, pageFields(r.File), terms, false)
		r.Text = strings.TrimSpace(r.File.Lines[r.Line-1])
		r.Score += bonus
		if !copies(r.File, r.Line) {
			r.Score -= noCommand
		}
	}
	best()
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// top keeps the n refs with the highest scores, in the order they came.
func top(rs []Ref, n int) []Ref {
	if len(rs) <= n {
		return rs
	}
	scores := make([]float64, len(rs))
	for i, r := range rs {
		scores[i] = r.Score
	}
	slices.Sort(scores)
	least := scores[len(scores)-n]
	above := 0
	for _, r := range rs {
		if r.Score > least {
			above++
		}
	}
	level := n - above // how many of those that tie for the last places fit
	out := make([]Ref, 0, n)
	for _, r := range rs {
		if r.Score > least {
			out = append(out, r)
		} else if r.Score == least && level > 0 {
			out = append(out, r)
			level--
		}
	}
	return out
}

func pageFields(f *refs.File) []field {
	return []field{{f.LowTitle, label}, {f.LowPath, label}}
}

// matchFile is the file's sections that match every term, without their best lines.
func matchFile(f *refs.File, terms []term, usage map[string]Usage, now time.Time) []Ref {
	page := pageFields(f)
	whole := f.LowText(0, len(f.Low))
	for _, t := range terms {
		// a word that is nowhere in the file rules out all its sections at once
		if !t.not && !t.fuzzy && !strings.Contains(page[0].text, t.text) && !strings.Contains(page[1].text, t.text) && !strings.Contains(whole, t.text) {
			return nil
		}
	}
	var out []Ref
	for _, sec := range f.Sections {
		quality, ok := matchSection(f, sec, page, terms)
		if !ok {
			continue
		}
		r := Ref{File: f, Section: sec, Score: quality}
		if len(usage) > 0 {
			r.Score += Boost(usage[r.rid()], now)
		}
		out = append(out, r)
	}
	return out
}

func (r *Ref) rid() string {
	if r.File.Source == "" { // every note has one
		return "pad:" + r.File.Path
	}
	return "ref:" + r.File.Source + "/" + r.File.Path + "#" + r.Section.Heading
}

// body is the lines under a section's heading, as indexes into the file's lines.
func body(sec refs.Section) (int, int) {
	from := sec.Start - 1
	if sec.Level > 0 {
		from++
	}
	return from, sec.End
}

func matchSection(f *refs.File, sec refs.Section, page []field, terms []term) (float64, bool) {
	head := field{sec.LowHeading, strong}
	from, to := body(sec)
	total := 0.0
	for _, t := range terms {
		best := score(head, t)
		for _, p := range page {
			best = max(best, score(p, t))
		}
		// a line with the word at the start of a word: stop looking once there is one, or the heading beats it
		const most = weak * 1.5
		if best < most && (t.fuzzy || strings.Contains(f.LowText(from, to), t.text)) {
			for i := from; i < to && best < most; i++ {
				best = max(best, score(field{f.Low[i], weak}, t))
				if t.not && best > 0 {
					break
				}
			}
		}
		if t.not {
			if best > 0 {
				return 0, false
			}
			continue
		}
		if best == 0 {
			return 0, false
		}
		total += best
	}
	return total, true
}

// isCommand is worth a little more than one matched word: a command that matches one word is a better line to show and
// copy than its comment that matches two.
const isCommand = 1.6

// noCommand is what a section loses when its best line has nothing to copy, so that a page's title doesn't come before
// the commands under it. It is less than a matched heading is worth, so notes that are only prose are still found.
const noCommand = 2.0

// maxMatches is the most lines of one section that Tab steps through.
const maxMatches = 20

// bestLine is the line under the heading that matches the most words, with commands preferred, and a bonus for how
// well it matches. A word the page is about says little about a line in it, so it counts for half: in the page about
// worktrees, "worktree rebase" means the line with the rebase.
//
// The other lines with as many of the words are returned too, in order. By qr's rule a heading or a comment stands for
// the first command under it, so a match is usually a line worth copying.
//
// In a whole page most is true: only the lines with the most words can be the best one, because a page has a command for
// nearly any one word of a query.
func bestLine(f *refs.File, sec refs.Section, page []field, terms []term, mostWords bool) (int, []int, float64) {
	line, most := sec.Start, 0.0
	worth := make([]float64, len(terms))
	for i, t := range terms {
		worth[i] = 1
		for _, p := range page {
			if score(p, t) > 0 {
				worth[i] = 0.5
			}
		}
	}
	from, to := body(sec)
	var lines []int // those with the most words so far
	words := 0
	for i := from; i < to; i++ {
		if isContents(f.Low[i]) {
			continue
		}
		s, n := 0.0, 0
		for k, t := range terms {
			if t.not {
				continue
			}
			if v := score(field{f.Low[i], weak}, t); v > 0 {
				s += worth[k] * v
				n++
			}
		}
		if s > 0 && f.Code[i] && !isComment(f.Low[i]) {
			s += isCommand
		}
		if mostWords && n > words {
			most = 0
		}
		if s > most && (!mostWords || n >= words) {
			line, most = i+1, s
		}
		if n > words {
			words, lines = n, lines[:0]
		}
		if n > 0 && n == words {
			lines = append(lines, i+1)
		}
	}
	// a heading with every word stands for its first command, ahead of a sentence under it that has them too
	if sec.Level > 0 && !f.Code[line-1] && headed(sec, terms) {
		if first := command(f, sec, sec.Start); f.Code[first-1] {
			lines = append(lines, line)
			line = first
		}
	}
	line = command(f, sec, line)
	matches := []int{line}
	for _, l := range lines {
		matches = append(matches, command(f, sec, l))
	}
	slices.Sort(matches)
	matches = slices.Compact(matches)
	if len(matches) > maxMatches { // keep the best line among them
		at := max(0, min(slices.Index(matches, line)-maxMatches/2, len(matches)-maxMatches))
		matches = matches[at : at+maxMatches]
	}
	return line, matches, most / 2
}

// headed says whether a section's heading has every word.
func headed(sec refs.Section, terms []term) bool {
	for _, t := range terms {
		if !t.not && score(field{sec.LowHeading, strong}, t) == 0 {
			return false
		}
	}
	return true
}

// isContents says whether a line is from a page's own table of contents, "- [Undo](#undo)", which only repeats a heading.
func isContents(l string) bool {
	l = strings.TrimLeft(l, " \t-*+0123456789.")
	return strings.HasPrefix(l, "[") && strings.Contains(l, "](#") && strings.HasSuffix(strings.TrimSpace(l), ")")
}

// copies says whether a line has a command to copy: one in a code block, or a single `code span`.
func copies(f *refs.File, line int) bool {
	l := f.Low[line-1]
	if f.Code[line-1] {
		return !isComment(l)
	}
	return strings.Count(l, "`") == 2
}

func isComment(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "#") }

// command is the line that a line stands for: the first command of the section for its heading, the command under it
// for a comment in a code block, and otherwise the line itself.
func command(f *refs.File, sec refs.Section, line int) int {
	heading := sec.Level > 0 && line == sec.Start
	if under, ok := headingAt(f, line); ok && !heading { // a whole page has the headings of its sections in it
		sec, heading = under, true
	}
	_, to := body(sec)
	if !heading && (!f.Code[line-1] || !isComment(f.Low[line-1])) {
		return line
	}
	for i := line; i < to; i++ {
		if !f.Code[i] {
			if heading {
				continue
			}
			break
		}
		if strings.TrimSpace(f.Low[i]) != "" && !isComment(f.Low[i]) {
			return i + 1
		}
	}
	return line
}
