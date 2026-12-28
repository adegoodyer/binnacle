package search

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// MaxResults is the most links, and the most notes, that one query finds - in the browser and in bn.
const MaxResults = 50

// Prefix takes a leading kind off the query: "@" for links, "#" for refs, "*" for beacons, a "!" on its own for pads
// ("!word" is a word to exclude).
func Prefix(q string) (rest, kind string) {
	t := strings.TrimLeft(q, " ")
	switch {
	case strings.HasPrefix(t, "@"):
		return t[1:], "links"
	case strings.HasPrefix(t, "#"):
		return t[1:], "refs"
	case strings.HasPrefix(t, "*"):
		return t[1:], "beacons"
	case t == "!" || strings.HasPrefix(t, "! "):
		return t[1:], "pads"
	}
	return q, ""
}

// Words are the words of q that a result has to show, in lower case, for marking them in its text. Fuzzy words are left
// out because their letters can be anywhere.
func Words(q string) []string {
	var out []string
	for _, t := range parse(q) {
		if !t.not && !t.fuzzy {
			out = append(out, t.text)
		}
	}
	return out
}

// Pages ranks whole files for q, where Refs ranks their sections: every word may be anywhere in the file. A query with
// nothing to look for gives every file, in the order given. Line is 0 when no line under the title matched.
func Pages(files []*refs.File, q string, usage map[string]Usage, now time.Time, limit int) []Ref {
	terms := parse(q)
	looking := Looking(q)
	if !looking {
		usage = nil
	}
	var out []Ref
	for _, f := range files {
		whole := *f
		whole.Sections = []refs.Section{{Start: 1, End: len(f.Lines)}}
		for _, r := range matchFile(&whole, terms, usage, now) {
			r.File = f
			r.RID = r.rid()
			if looking {
				line, matches, bonus := bestLine(f, r.Section, pageFields(f), terms, true)
				if bonus > 0 {
					r.Line, r.Matches = line, matches
					r.Text = strings.TrimSpace(f.Lines[line-1])
					r.Score += bonus
				}
			}
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// headingAt is the section whose heading is on a line, when one is.
func headingAt(f *refs.File, line int) (refs.Section, bool) {
	i, ok := slices.BinarySearchFunc(f.Sections, line, func(s refs.Section, l int) int { return s.Start - l })
	if !ok || f.Sections[i].Level == 0 {
		return refs.Section{}, false
	}
	return f.Sections[i], true
}
