package http

import (
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/icons"
	"github.com/adegoodyer/binnacle/internal/status"
)

// The states a checked link can be in - status.Up, Down and Checking.
const (
	StateUp       = status.Up
	StateDown     = status.Down
	StateChecking = status.Checking
)

// Statuses gives a checked URL's state - *status.Checker. strict is whether only 2xx counts as up (an explicit
// check:); detail is the status code or why there was no answer; at is when, zero before the first check. With none,
// every checked link shows as checking.
type Statuses interface {
	Check(url string, strict bool) (state, detail string, at time.Time)
	Version(src dashboard.VersionSource) string // the running version read from src, "" when there is none
}

// dashView is what the dashboard page shows: the sidebar, then each group as an apps table, a list or both.
type dashView struct {
	Down, Checking, Up int        // checked links in each state, across the whole dashboard
	Downs              []downLink // each link that is down, for the top bar's status
	LastCheck          string     // when the newest answer came, "" before the first
	CheckedEvery       string     // check.interval as people write it: "30s", "5m"
	Sections           []section
	Tags               []tagCount
	Tag, Status        string // the filter in the URL; empty = none
	Shown              int    // entries shown under the filter
	Groups             []groupView
	Blocks             []block         // the groups in file order: one with apps on its own, a run of lists side by side
	PollURL            string          // where the page fetches the statuses again, with its filter
	Every              int             // seconds between those fetches - check.interval
	IDs                string          // the entries the page shows, space-separated - the polled update covers only these
	Only               map[string]bool // in the polled update: the entries to send
}

// downLink is a link that is down, as the top bar's status lists it.
type downLink struct{ RID, Name, Env, URL, Why, At string }

// block is a part of the page: a group with apps, full width, or a run of groups that are only lists, in columns.
type block struct {
	Wide  *groupView
	Lists []groupView
}

type section struct {
	ID, Name string
	Count    int
}

type tagCount struct {
	Name  string
	Count int
	On    bool
}

// groupView is a group of the page: its entries with environments as one table, a column per environment in the
// order the entries name them, and the rest as a list.
type groupView struct {
	ID, Name string
	Image    *icons.Icon
	Count    int
	Envs     []string
	Apps     []appRow
	Items    []itemRow
	HasLinks bool // an app in the group has links, so the table has a Links column
}

type appRow struct {
	ID, Name, Description, Key string
	Image                      icons.Icon
	Cells                      []cell
	Links                      []dashboard.Link
}

// cell is one environment of an app: its main link with the status, and its other kinds of link.
type cell struct {
	Env  string
	URL  string // "" = the app doesn't have this environment, shown as a dash
	Dot  *dot   // nil = not checked
	Note *note  // the button's second line; nil = it never has one
	Subs []dashboard.Link
}

// note is the small text with a status: the running version, or on an environment's button why it is down.
type note struct{ ID, Text string }

type itemRow struct {
	ID, Name, Description, URL string
	Image                      icons.Icon
	Dot                        *dot
	Note                       *note // the running version beside the dot; nil = the entry has no version
	Links                      []dashboard.Link
}

type dot struct {
	ID    string // the status's id on the page, which the polled update swaps in place
	State string // StateUp, StateDown or StateChecking
	Title string // the tooltip: the state, the status code or reason, and when it was found
	Why   string // the status code or reason alone
}

// newDashView builds the page for d. tag and status filter it to the entries with that tag, or with a link in that
// state; an unknown status is ignored.
func newDashView(d *dashboard.Dashboard, st Statuses, tag, status string) *dashView {
	v := &dashView{Tag: tag}
	if status == StateUp || status == StateDown || status == StateChecking {
		v.Status = status
	}
	tags := map[string]int{}
	ids := map[string]int{}
	var last time.Time
	for _, g := range d.Groups {
		id := anchor(g.Name)
		if ids[id]++; ids[id] > 1 {
			id += "-" + strconv.Itoa(ids[id]) // two names that differ only in punctuation
		}
		gv := groupView{ID: id, Name: g.Name, Image: g.Image}
		for _, e := range g.Entries {
			for _, t := range e.Tags {
				tags[t]++
			}
			states := map[string]bool{}
			if len(e.Envs) == 0 {
				it := itemRow{ID: e.ID, Name: e.Name, Description: e.Description, URL: e.URL(""), Image: e.Image, Links: e.Links}
				it.Dot = v.dot(d, st, e, "", states, &last)
				it.Note = versionNote(st, e, it.Dot)
				if v.keep(e, states) {
					gv.Items = append(gv.Items, it)
				}
				continue
			}
			row := appRow{ID: e.ID, Name: e.Name, Description: e.Description, Image: e.Image, Links: e.Links}
			// the key beside the name, unless it is the name itself
			if len(e.Keys) > 0 && !strings.EqualFold(e.Keys[0], e.Name) {
				row.Key = e.Keys[0]
			}
			for _, env := range e.Envs {
				if !slices.Contains(gv.Envs, env) {
					gv.Envs = append(gv.Envs, env)
				}
			}
			row.Cells = make([]cell, 0, len(e.Envs))
			for _, env := range e.Envs {
				c := cell{Env: env, URL: e.URL(env), Dot: v.dot(d, st, e, env, states, &last)}
				c.Note = noteFor(st, e, env, c.Dot)
				for _, r := range e.Rows[1:] {
					if u := r.URLs[env]; u != "" {
						c.Subs = append(c.Subs, dashboard.Link{Name: r.Kind, URL: u})
					}
				}
				row.Cells = append(row.Cells, c)
			}
			if v.keep(e, states) {
				gv.Apps = append(gv.Apps, row)
				gv.HasLinks = gv.HasLinks || len(row.Links) > 0
			}
		}
		// every app gets a cell per column, in the group's order - a dash where it doesn't have the environment
		for i := range gv.Apps {
			gv.Apps[i].Cells = aligned(gv.Envs, gv.Apps[i].Cells)
		}
		gv.Count = len(gv.Apps) + len(gv.Items)
		v.Shown += gv.Count
		v.Sections = append(v.Sections, section{ID: gv.ID, Name: gv.Name, Count: gv.Count})
		if gv.Count > 0 {
			v.Groups = append(v.Groups, gv)
		}
	}
	for i := range v.Groups {
		g := &v.Groups[i]
		switch {
		case len(g.Apps) > 0:
			v.Blocks = append(v.Blocks, block{Wide: g})
		case len(v.Blocks) > 0 && v.Blocks[len(v.Blocks)-1].Wide == nil:
			last := &v.Blocks[len(v.Blocks)-1]
			last.Lists = append(last.Lists, *g)
		default:
			v.Blocks = append(v.Blocks, block{Lists: []groupView{*g}})
		}
	}
	var shown []string
	for _, g := range v.Groups {
		for _, a := range g.Apps {
			shown = append(shown, a.ID)
		}
		for _, it := range g.Items {
			shown = append(shown, it.ID)
		}
	}
	if !last.IsZero() {
		v.LastCheck = last.Format("15:04:05")
	}
	v.CheckedEvery = shortDuration(d.Check.Interval)
	v.IDs = strings.Join(shown, " ")
	v.PollURL = "/status"
	if q := filterQuery(tag, v.Status); q != "" {
		v.PollURL += "?" + q
	}
	// the page asks at half the checks' interval, so a change shows within about 1.5 intervals rather than two
	v.Every = int(d.Check.Interval / 2 / time.Second)
	if v.Every < 5 {
		v.Every = 15 // a dashboard built in a test, with no settings
	}
	for t, n := range tags {
		v.Tags = append(v.Tags, tagCount{Name: t, Count: n, On: t == tag})
	}
	sort.Slice(v.Tags, func(i, j int) bool { return v.Tags[i].Name < v.Tags[j].Name })
	return v
}

// shortDuration is d without the zero units time.Duration writes: 5m, not 5m0s.
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// dot is the status of e in env, counted in the sidebar, or nil when it isn't checked. last is moved on to its check's
// time when that is newer.
func (v *dashView) dot(d *dashboard.Dashboard, st Statuses, e dashboard.Entry, env string, states map[string]bool, last *time.Time) *dot {
	target := d.CheckTarget(e, env)
	if target == "" {
		return nil
	}
	state, detail, at := StateChecking, "", time.Time{}
	if st != nil {
		state, detail, at = st.Check(target, e.Check != "")
	}
	if at.After(*last) {
		*last = at
	}
	switch state {
	case StateUp:
		v.Up++
	case StateDown:
		v.Down++
		v.Downs = append(v.Downs, downLink{RID: strings.TrimSuffix(e.ID+"|"+env, "|"), Name: e.Name, Env: env, URL: e.URL(env), Why: detail, At: at.Format("15:04:05")})
	default:
		state = StateChecking
		v.Checking++
	}
	states[state] = true
	title := state
	switch {
	case at.IsZero():
		title += " - not checked yet"
	case detail != "":
		title += " - " + detail + " at " + at.Format("15:04:05")
	default:
		title += " at " + at.Format("15:04:05")
	}
	return &dot{ID: statusID(e, env), State: state, Title: title, Why: detail}
}

// statusID is the id of a link's status on the page, which the polled update finds it by.
func statusID(e dashboard.Entry, env string) string {
	id := "st-" + e.ID
	if env != "" {
		id += "--" + strings.TrimPrefix(anchor(env), "g-")
	}
	return id
}

// noteFor is what stands under the state on env's button: why it is down, or else the version it runs.
func noteFor(st Statuses, e dashboard.Entry, env string, d *dot) *note {
	src := e.VersionSource(env)
	if src.URL == "" && d == nil {
		return nil
	}
	n := &note{ID: statusID(e, env) + "-v"}
	switch {
	case d != nil && d.State == StateDown:
		n.Text = shortWhy(d.Why)
	case src.URL != "" && st != nil:
		n.Text = st.Version(src)
	}
	return n
}

// versionNote is the version a single link's row shows beside its dot. It is empty while the link is down: the row
// says "down" there instead, and the last version read may not be the one that runs.
func versionNote(st Statuses, e dashboard.Entry, d *dot) *note {
	src := e.VersionSource("")
	if src.URL == "" {
		return nil
	}
	n := &note{ID: statusID(e, "") + "-v"}
	if st != nil && (d == nil || d.State != StateDown) {
		n.Text = st.Version(src)
	}
	return n
}

// shortWhy fits a reason on a button; the dot's tooltip has it in full.
func shortWhy(why string) string {
	switch {
	case strings.HasPrefix(why, "timed out"):
		return "timed out"
	case why == "connection refused":
		return "refused"
	case why == "no such host":
		return "no host"
	case strings.HasPrefix(why, "certificate"):
		return "bad cert"
	}
	return why
}

// keep is whether the filter shows e.
func (v *dashView) keep(e dashboard.Entry, states map[string]bool) bool {
	if v.Tag != "" && !slices.Contains(e.Tags, v.Tag) {
		return false
	}
	return v.Status == "" || states[v.Status]
}

func aligned(envs []string, cells []cell) []cell {
	out := make([]cell, len(envs))
	for i, env := range envs {
		out[i] = cell{Env: env}
		for _, c := range cells {
			if c.Env == env {
				out[i] = c
			}
		}
	}
	return out
}

// anchor is a group's id on the page: "Storage and Backup" is storage-and-backup.
func anchor(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return "g-" + strings.TrimSuffix(b.String(), "-")
}

func filterQuery(tag, status string) string {
	q := url.Values{}
	if tag != "" {
		q.Set("tag", tag)
	}
	if status != "" {
		q.Set("status", status)
	}
	return q.Encode()
}

// filterURL is the page with one filter set, or cleared when it is the one already on - so a second click undoes it.
func filterURL(key, value, current string) string {
	if value == current {
		return "/"
	}
	return "/?" + url.Values{key: {value}}.Encode()
}
