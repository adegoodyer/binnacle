package search

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// Pad is a pad's text ready for Pads: the whole pad is one section, because a pad is short and seldom has headings.
func Pad(name, text string) *refs.File {
	f := refs.Parse(name, text)
	f.Title, f.LowTitle, f.LowPath = name, name, name // names are lower case already
	f.Sections = []refs.Section{{Start: 1, End: len(f.Lines)}}
	return f
}

// Looking says whether q has a word to find, and not only words to leave out.
func Looking(q string) bool {
	return slices.ContainsFunc(parse(q), func(t term) bool { return !t.not })
}

// Pads ranks the pads for q by the same rules as Refs. The words may be in a pad's name or on any of its lines. A query
// with nothing to look for lists every pad, in the order given.
//
// Line is 0 when the words are only in the name, or there are none. Text is then the pad's first line with anything on
// it, to show what the pad holds, and is empty for an empty pad.
func Pads(files []*refs.File, q string, usage map[string]Usage, now time.Time, limit int) []Ref {
	terms := parse(q)
	if !Looking(q) {
		usage = nil
	}
	var out []Ref
	for _, f := range files {
		for _, r := range matchFile(f, terms, usage, now) {
			r.RID = r.rid()
			line, matches, bonus := bestLine(f, r.Section, pageFields(f), terms, false)
			if bonus > 0 {
				r.Line, r.Matches = line, matches
				r.Text = strings.TrimSpace(f.Lines[line-1])
				r.Score += bonus
			} else {
				r.Text = firstText(f.Lines)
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

func firstText(lines []string) string {
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}
