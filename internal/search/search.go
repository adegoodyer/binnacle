// Package search finds dashboard links (and, later, refs and pads) for a query, with qr's rules so the same query
// finds the same thing in the browser and in bn:
//
//   - each word matches anywhere, case-insensitively, in any order, and all must appear - "stag" finds "staging"
//   - 'word matches fuzzily: its letters in order, with anything between
//   - !word excludes; ^word must start a field and word$ end one
//
// A result's score is how well it matched - words in its name, key, keywords, environment or kind of link count more
// than words in its description, tags or host, and a word that starts a word counts more - plus a boost from how much
// this device has used it, decayed so that what was used this week outranks what was used last month.
package search

import (
	"math"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/icons"
)

// MaxQuery is the longest query answered, in characters - a palette query is a few words.
const MaxQuery = 200

// HalfLife is how long it takes a result's usage boost to halve.
const HalfLife = 7 * 24 * time.Hour

// The weights of the fields a word can match in.
const (
	strong = 3.0 // the name, a key
	label  = 2.0 // the environment, the kind of link
	weak   = 1.0 // the description, the tags, the host
)

// Doc is one thing a search can find: a link, for now.
type Doc struct {
	RID    string     // the id the browser's usage history uses: "argo-cd", "ledger|staging", "ledger|staging|admin", "ledger||repo"
	Kind   string     // "link"
	Label  []string   // shown joined by " · ": the name, then the environment and the kind of link
	URL    string     // where it opens
	Where  string     // the URL as shown: host and path, with the entry's key first when it has one
	Icon   icons.Icon // the entry's icon
	Check  string     // the URL its status comes from (dashboard.CheckTarget); empty when it has no status
	Strict bool       // whether only 2xx counts as up - an explicit check:
	order  int        // its place on the page, the last tiebreak

	fields []field
}

type field struct {
	text   string // lower case
	weight float64
}

// Usage is how much this device has used a result: Score is a decayed count of opens, as of Last.
type Usage struct {
	Score float64   `json:"score"`
	Last  time.Time `json:"last"`
}

// Result is a doc that matched, with its score.
type Result struct {
	Doc
	Score float64
}

// Index is every link on the dashboard, in page order.
func Index(d *dashboard.Dashboard) []Doc {
	var docs []Doc
	add := func(doc Doc) {
		doc.order = len(docs)
		docs = append(docs, doc)
	}
	for _, e := range d.Entries() {
		base := []field{{lower(e.Name), strong}}
		for _, k := range e.Keys {
			base = append(base, field{lower(k), strong})
		}
		for _, k := range e.Keywords {
			base = append(base, field{lower(k), label}) // chosen to find it by, so above a word in the description
		}
		if e.Description != "" {
			base = append(base, field{lower(e.Description), weak})
		}
		for _, t := range e.Tags {
			base = append(base, field{lower(t), weak})
		}
		with := func(u string, extra ...field) []field {
			fs := append(append([]field{}, base...), extra...)
			if h := host(u); h != "" {
				fs = append(fs, field{h, weak})
			}
			return fs
		}
		key := ""
		if len(e.Keys) > 0 {
			key = "key " + e.Keys[0] + " · "
		}
		strict := e.Check != ""
		if len(e.Envs) == 0 {
			u := e.URL("")
			add(Doc{RID: e.ID, Kind: "link", Label: []string{e.Name}, URL: u, Where: key + where(u), Icon: e.Image,
				Check: d.CheckTarget(e, ""), Strict: strict, fields: with(u)})
		}
		for _, env := range e.Envs {
			if u := e.URL(env); u != "" {
				add(Doc{RID: e.ID + "|" + env, Kind: "link", Label: []string{e.Name, env}, URL: u, Where: key + where(u), Icon: e.Image,
					Check: d.CheckTarget(e, env), Strict: strict, fields: with(u, field{lower(env), label})})
			}
			for _, r := range e.Rows[1:] {
				if u := r.URLs[env]; u != "" {
					add(Doc{RID: e.ID + "|" + env + "|" + r.Kind, Kind: "link", Label: []string{e.Name, env, r.Kind}, URL: u, Where: key + where(u), Icon: e.Image,
						fields: with(u, field{lower(env), label}, field{lower(r.Kind), label})})
				}
			}
		}
		for _, l := range e.Links {
			add(Doc{RID: e.ID + "||" + l.Name, Kind: "link", Label: []string{e.Name, l.Name}, URL: l.URL, Where: key + where(l.URL), Icon: e.Image,
				fields: with(l.URL, field{lower(l.Name), label})})
		}
	}
	return docs
}

// term is one word of a query.
type term struct {
	text         string
	fuzzy, not   bool
	prefix, suff bool
}

func parse(q string) []term {
	var ts []term
	for _, w := range strings.Fields(lower(q)) {
		t := term{}
		if strings.HasPrefix(w, "!") {
			t.not, w = true, w[1:]
		}
		switch {
		case strings.HasPrefix(w, "'"):
			t.fuzzy, w = true, w[1:]
		case strings.HasPrefix(w, "^"):
			t.prefix, w = true, w[1:]
		}
		if strings.HasSuffix(w, "$") && !t.fuzzy {
			t.suff, w = true, strings.TrimSuffix(w, "$")
		}
		if w != "" {
			t.text = w
			ts = append(ts, t)
		}
	}
	return ts
}

// Search ranks docs for q. A query with no words to match lists what has been used, most recent first - the
// palette's recently used list. limit caps the results; now is when the usage is decayed to.
func Search(docs []Doc, q string, usage map[string]Usage, now time.Time, limit int) []Result {
	terms := parse(q)
	positive := 0
	for _, t := range terms {
		if !t.not {
			positive++
		}
	}
	var out []Result
	for _, d := range docs {
		quality, ok := match(d.fields, terms)
		if !ok {
			continue
		}
		if positive == 0 {
			u := usage[d.RID]
			if u.Score > 0 && !u.Last.IsZero() {
				out = append(out, Result{Doc: d, Score: float64(u.Last.UnixMilli())})
			}
			continue
		}
		out = append(out, Result{Doc: d, Score: quality + Boost(usage[d.RID], now)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].order < out[j].order
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Boost is a result's usage boost: its decayed count of opens, decayed again to now, on a log scale so that heavy
// use helps but never buries a better match. A result never used, or used long ago, gets nothing.
func Boost(u Usage, now time.Time) float64 {
	if u.Score <= 0 || u.Last.IsZero() {
		return 0
	}
	age := now.Sub(u.Last)
	if age < 0 {
		age = 0
	}
	decayed := u.Score * math.Pow(0.5, float64(age)/float64(HalfLife))
	if decayed < 0.05 {
		return 0
	}
	return math.Min(6, 2*math.Log2(1+decayed))
}

// match is how well the fields match every term, and whether they do at all.
func match(fields []field, terms []term) (float64, bool) {
	total := 0.0
	for _, t := range terms {
		best := 0.0
		for _, f := range fields {
			if s := score(f, t); s > best {
				best = s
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

// score is how well one term matches one field: its weight, more when the term starts a word or is the whole
// field, much less for a fuzzy match; 0 when it doesn't match.
func score(f field, t term) float64 {
	if t.fuzzy {
		if fuzzy(f.text, t.text) {
			return f.weight * 0.3
		}
		return 0
	}
	switch {
	case t.prefix && !strings.HasPrefix(f.text, t.text):
		return 0
	case t.suff && !strings.HasSuffix(f.text, t.text):
		return 0
	}
	i := strings.Index(f.text, t.text)
	if i < 0 {
		return 0
	}
	s := f.weight
	if i == 0 || !wordRune(lastRune(f.text[:i])) {
		s *= 1.5 // starts a word: "stag" in "staging" beats "stag" in "backstage"
	}
	if len(t.text) == len(f.text) {
		s *= 1.3 // the whole field: the key "lk" itself
	}
	return s
}

// fuzzy is whether the letters of t appear in s in order.
func fuzzy(s, t string) bool {
	for _, r := range t {
		i := strings.IndexRune(s, r)
		if i < 0 {
			return false
		}
		s = s[i+utf8.RuneLen(r):]
	}
	return true
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func lower(s string) string { return strings.ToLower(s) }

// where is a URL as shown: its host and path, without the scheme or a trailing slash.
func where(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return u
	}
	return p.Host + strings.TrimSuffix(p.EscapedPath(), "/")
}

func host(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return lower(p.Hostname())
}

// Open is u after one more open at t: the count so far, decayed to t, plus one. The browser's page script and bn
// keep usage the same way.
func (u Usage) Open(t time.Time) Usage {
	s := 0.0
	if !u.Last.IsZero() {
		age := t.Sub(u.Last)
		if age < 0 {
			age = 0
		}
		s = u.Score * math.Pow(0.5, float64(age)/float64(HalfLife))
	}
	return Usage{Score: s + 1, Last: t}
}
