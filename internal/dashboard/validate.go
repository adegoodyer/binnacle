package dashboard

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// validator checks entries across every file, so a name or key used twice is caught wherever the two are.
type validator struct {
	l      *loader
	d      *Dashboard
	ids    map[string]string // entry id -> where it was first seen
	keys   map[string]string // palette key -> where it was first seen
	order  []string          // group names, first seen first
	byName map[string]*Group
}

func newValidator(l *loader, d *Dashboard) *validator {
	return &validator{l: l, d: d, ids: map[string]string{}, keys: map[string]string{}, byName: map[string]*Group{}}
}

func (v *validator) merged() []Group {
	out := make([]Group, 0, len(v.order))
	for _, name := range v.order {
		out = append(out, *v.byName[name])
	}
	return out
}

func (v *validator) groups(file string, doc *yaml.Node, raw []rawGroup) {
	for gi, rg := range raw {
		g, ok := v.byName[rg.Name]
		if !ok {
			g = &Group{Name: rg.Name}
			v.byName[rg.Name] = g
			v.order = append(v.order, rg.Name)
		}
		if rg.Icon != "" && v.d.Icons != nil {
			ic, err := v.d.Icons.Find(rg.Name, rg.Icon, "")
			if err != nil {
				v.l.add(file, lineOf(doc, "groups", strconv.Itoa(gi), "icon"), "group %q: %v", rg.Name, err)
			} else {
				g.Icon, g.Image = rg.Icon, &ic
			}
		}
		for ei, re := range rg.Entries {
			line := lineOf(doc, "groups", strconv.Itoa(gi), "entries", strconv.Itoa(ei))
			if e, ok := v.entry(file, line, re); ok {
				g.Entries = append(g.Entries, e)
			}
		}
	}
}

// entry checks one entry and works out its links. ok is false when it has a problem.
func (v *validator) entry(file string, line int, re rawEntry) (Entry, bool) {
	before := len(v.l.problems)
	at := fmt.Sprintf("%s:%d", file, line)
	e := Entry{
		ID: slug(re.Name), Name: re.Name, Description: re.Description, Icon: re.Icon,
		Keys: re.Keys, Keywords: re.Keywords, Tags: re.Tags, Search: re.Search, Check: re.Check.URL, NoCheck: re.Check.Off, Version: re.Version,
		File: file, Line: line,
	}
	label := fmt.Sprintf("entry %q", re.Name)
	if v.d.Icons != nil {
		ic, err := v.d.Icons.Find(re.Name, re.Icon, re.URL)
		if err != nil {
			v.l.add(file, line, "%s: %v", label, err)
		}
		e.Image = ic
	}

	if e.ID == "" {
		v.l.add(file, line, "%s: the name needs a letter or digit", label)
	} else if first, dup := v.ids[e.ID]; dup {
		v.l.add(file, line, "%s: the name is already used at %s", label, first)
	} else {
		v.ids[e.ID] = at
	}
	for _, k := range re.Keys {
		if first, dup := v.keys[k]; dup {
			v.l.add(file, line, "%s: the key %q is already used at %s", label, k, first)
		} else {
			v.keys[k] = at
		}
	}

	switch {
	case re.Envs.Set != "":
		set, ok := v.d.EnvSets[re.Envs.Set]
		if !ok {
			v.l.add(file, line, "%s: no environment set %q under envs", label, re.Envs.Set)
		}
		e.Envs = set
	case len(re.Envs.List) > 0:
		e.Envs = re.Envs.List
	}
	hasEnvs := re.Envs.Set != "" || len(re.Envs.List) > 0

	v.l.template(file, line, label+" url", re.URL, "env", hasEnvs)
	for _, r := range re.Rows {
		if r.Name == "open" {
			v.l.add(file, line, "%s: rows.open - the main link is url", label)
		}
		v.l.template(file, line, label+" rows."+r.Name, r.URL, "env", hasEnvs)
	}
	for _, o := range re.Override {
		if !hasEnvs {
			v.l.add(file, line, "%s: override needs envs", label)
			break
		}
		if !slices.Contains(e.Envs, o.Name) {
			v.l.add(file, line, "%s: override.%s - %q isn't one of its environments", label, o.Name, o.Name)
		}
		v.l.template(file, line, label+" override."+o.Name, o.URL, "", false)
	}
	for _, lk := range re.Links {
		v.l.template(file, line, label+" links."+lk.Name, lk.URL, "", false)
		e.Links = append(e.Links, lk)
	}
	if re.Search != "" {
		v.l.template(file, line, label+" search", re.Search, "q", true)
		if len(re.Keys) == 0 {
			v.l.add(file, line, "%s: search needs keys - typing the first key starts the hand-off", label)
		}
	}
	if re.Check.URL != "" {
		v.l.template(file, line, label+" check", re.Check.URL, "env", hasEnvs)
	}
	if re.Version != "" {
		v.l.template(file, line, label+" version", re.Version, "env", hasEnvs)
		if !hasEnvs {
			v.l.add(file, line, "%s: version needs envs - it is shown on an environment's button", label)
		}
	}
	if len(v.l.problems) > before {
		return Entry{}, false
	}

	// the links per environment: the url pattern (or an override), then each row's pattern
	envs := e.Envs
	if !hasEnvs {
		envs = []string{""}
	}
	open := Row{Kind: "open", URLs: map[string]string{}}
	for _, env := range envs {
		open.URLs[env] = strings.ReplaceAll(re.URL, "{env}", env)
	}
	for _, o := range re.Override {
		open.URLs[o.Name] = o.URL
	}
	e.Rows = append(e.Rows, open)
	for _, r := range re.Rows {
		row := Row{Kind: r.Name, URLs: map[string]string{}}
		for _, env := range envs {
			row.URLs[env] = strings.ReplaceAll(r.URL, "{env}", env)
		}
		e.Rows = append(e.Rows, row)
	}
	return e, true
}

var placeholder = regexp.MustCompile(`\{([^{}]*)\}`)

// template checks a URL that may hold one placeholder (allowed, "" for none): no other placeholder, the allowed one
// only when it can be filled (ok - an entry with envs, for {env}), required when it's {q} or {path}, and http or https.
func (l *loader) template(file string, line int, what, s, allowed string, ok bool) {
	for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
		switch {
		case m[1] != allowed:
			l.add(file, line, "%s: unknown placeholder {%s}", what, m[1])
		case !ok:
			l.add(file, line, "%s: uses {%s} but has no envs", what, m[1])
		}
	}
	if (allowed == "q" || allowed == "path") && !strings.Contains(s, "{"+allowed+"}") {
		l.add(file, line, "%s: needs {%s} where the %s goes", what, allowed, map[string]string{"q": "search", "path": "file's path"}[allowed])
	}
	// a link is only ever http or https: javascript: or data: in a config would run in the page
	u, err := url.Parse(placeholder.ReplaceAllString(s, "x"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		l.add(file, line, "%s: %q isn't an http or https URL", what, s)
	}
}

// slug is the name in lower case, with every run of other characters as one dash: "Argo CD" -> "argo-cd".
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	return b.String()
}
