package search

import (
	"sort"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// Ref is a section of a note that matched.
type Ref struct {
	RID     string // "ref:notes/git.md#Undo"
	File    *refs.File
	Section refs.Section
	Line    int    // the best line's number, counted from 1; the heading's when no line under it matched
	Text    string // that line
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
	var out []Ref
	for _, src := range ix.Sources {
		for _, f := range src.Files {
			page := []field{{lower(f.Title), label}, {lower(f.Path), label}}
			for _, sec := range f.Sections {
				quality, ok := matchSection(f, sec, page, terms)
				if !ok {
					continue
				}
				r := Ref{RID: "ref:" + f.Source + "/" + f.Path + "#" + sec.Heading, File: f, Section: sec}
				bonus := 0.0
				r.Line, bonus = bestLine(f, sec, page, terms)
				r.Text = strings.TrimSpace(f.Lines[r.Line-1])
				r.Score = quality + bonus + Boost(usage[r.RID], now)
				out = append(out, r)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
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
	head := field{lower(sec.Heading), strong}
	from, to := body(sec)
	total := 0.0
	for _, t := range terms {
		best := score(head, t)
		for _, p := range page {
			best = max(best, score(p, t))
		}
		// a line can't score more than this, so stop looking once there is one that does or the heading beats it
		const most = weak * 1.5 * 1.3
		for i := from; i < to && best < most; i++ {
			best = max(best, score(field{f.Low[i], weak}, t))
			if t.not && best > 0 {
				break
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

// bestLine is the line under the heading that matches the most words, with commands preferred, and a bonus for how
// well it matches. A word the page is about says little about a line in it, so it counts for half: in the page about
// worktrees, "worktree rebase" means the line with the rebase.
func bestLine(f *refs.File, sec refs.Section, page []field, terms []term) (int, float64) {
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
	for i := from; i < to; i++ {
		s := 0.0
		for n, t := range terms {
			if !t.not {
				s += worth[n] * score(field{f.Low[i], weak}, t)
			}
		}
		if s > 0 && f.Code[i] && !strings.HasPrefix(strings.TrimSpace(f.Low[i]), "#") {
			s += isCommand
		}
		if s > most {
			line, most = i+1, s
		}
	}
	return line, most / 2
}
