package http

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

// fakeStatuses answers from a map; any other URL hasn't been checked yet
type fakeStatuses map[string]string

func (f fakeStatuses) Check(url string, _ bool) (string, string, time.Time) {
	if s, ok := f[url]; ok {
		detail := "HTTP 200"
		if s == StateDown {
			detail = "HTTP 503"
		}
		return s, detail, time.Date(2026, 12, 23, 14, 2, 3, 0, time.UTC)
	}
	return StateChecking, "", time.Time{}
}

func (f fakeStatuses) Version(src dashboard.VersionSource) string {
	return map[string]string{"https://deploys.example.internal/api/version data.version": "3.6.7", "http://web.ledger-prod.svc/version.json": "v0.6.0", "http://web.ledger-staging.svc/version.json": "v0.7.0"}[strings.TrimSpace(src.URL+" "+src.Field)]
}

func loadGood(t *testing.T) *dashboard.Dashboard {
	t.Helper()
	d, probs := dashboard.Load("../dashboard/testdata/good/binnacle.yaml")
	if probs != nil {
		t.Fatal(probs)
	}
	return d
}

var statuses = fakeStatuses{
	"https://deploys.example.internal":      StateUp,
	"https://certs.example.internal":        StateDown,
	"http://web.ledger-dev.svc/healthz":     StateUp,
	"http://web.ledger-staging.svc/healthz": StateDown,
}

// UAT 1.5, 1.6, 1.7, 1.8: groups in file order, apps as a table with a column per environment, an override, the
// other kinds of link under the main one, a dash for a missing environment, the Links column, the rest as lists
func TestDashView(t *testing.T) {
	v := newDashView(loadGood(t), statuses, "", "")
	if len(v.Groups) != 2 || v.Groups[0].Name != "Platform" || v.Groups[1].Name != "Apps" {
		t.Fatalf("groups in file order, the include merged: %+v", v.Groups)
	}
	if len(v.Sections) != 2 || v.Sections[1].ID != "g-apps" || v.Sections[1].Count != 2 {
		t.Errorf("sections: %+v", v.Sections)
	}
	apps := v.Groups[1]
	if strings.Join(apps.Envs, ",") != "dev,staging,prod" || len(apps.Apps) != 1 || len(apps.Items) != 1 || apps.HasLinks {
		t.Fatalf("Apps: ledger in the table, certs in the list: %+v", apps)
	}
	ledger := apps.Apps[0]
	if ledger.Key != "led" || len(ledger.Cells) != 3 {
		t.Fatalf("ledger: %+v", ledger)
	}
	d2 := loadGood(t)
	d2.Groups[1].Entries[1].Keys = []string{"Ledger"}
	if k := newDashView(d2, nil, "", "").Groups[1].Apps[0].Key; k != "" {
		t.Errorf("a key that is the name itself isn't shown again: %q", k)
	}
	prod := ledger.Cells[2]
	if prod.URL != "https://ledger.example.com" || prod.Dot == nil || prod.Dot.State != StateChecking {
		t.Errorf("prod is the override, checked through ledger's check: and not checked yet: %+v", prod)
	}
	staging := ledger.Cells[1]
	if staging.Dot == nil || staging.Dot.State != StateDown || staging.Dot.Title != "down - HTTP 503 at 14:02:03" || staging.Dot.ID != "st-ledger--staging" {
		t.Errorf("staging's status: %+v", staging.Dot)
	}
	if len(staging.Subs) != 2 || staging.Subs[0].Name != "admin" || staging.Subs[1].Name != "database" {
		t.Errorf("staging's other links, in order: %+v", staging.Subs)
	}
	if v.Down != 2 || v.Up != 2 || v.Checking != 1 {
		t.Errorf("counts: %d down, %d checking, %d up", v.Down, v.Checking, v.Up)
	}
	platform := v.Groups[0]
	if len(platform.Items) != 2 || platform.Items[1].Name != "Status Page" || platform.Items[1].Dot != nil {
		t.Errorf("Status Page has check: false, so no dot: %+v", platform.Items)
	}
	if len(v.Blocks) != 2 || v.Blocks[0].Wide != nil || len(v.Blocks[0].Lists) != 1 || v.Blocks[1].Wide == nil {
		t.Errorf("blocks: the Platform list, then Apps full width: %+v", v.Blocks)
	}
	if len(v.Tags) != 1 || v.Tags[0].Name != "gitops" || v.Tags[0].Count != 1 {
		t.Errorf("tags: %+v", v.Tags)
	}
}

// with no status checker yet, every checked link is checking - and an app missing an environment gets a dash
func TestDashViewNoStatuses(t *testing.T) {
	d := loadGood(t)
	d.Groups[1].Entries = append(d.Groups[1].Entries, dashboard.Entry{ID: "jar", Name: "jar", Envs: []string{"prod"},
		Rows: []dashboard.Row{{Kind: "open", URLs: map[string]string{"prod": "https://jar.example.internal"}}}})
	v := newDashView(d, nil, "", "")
	if v.Up != 0 || v.Down != 0 || v.Checking != 6 {
		t.Errorf("counts: %d down, %d checking, %d up", v.Down, v.Checking, v.Up)
	}
	jar := v.Groups[1].Apps[1]
	if len(jar.Cells) != 3 || jar.Cells[0].URL != "" || jar.Cells[1].URL != "" || jar.Cells[2].Env != "prod" || jar.Cells[2].Dot.Title != "checking - not checked yet" {
		t.Errorf("jar: dashes for dev and staging, prod last: %+v", jar.Cells)
	}
}

// UAT 1.9: a tag or a status filters the page; an unknown status is ignored; the sidebar counts stay whole
func TestDashViewFilters(t *testing.T) {
	d := loadGood(t)
	v := newDashView(d, statuses, "gitops", "")
	if v.Shown != 1 || len(v.Groups) != 1 || v.Groups[0].Items[0].Name != "Deploys" || !v.Tags[0].On {
		t.Errorf("tag gitops: %+v", v.Groups)
	}
	if v.Down != 2 || v.Up != 2 || v.Sections[1].Count != 0 {
		t.Errorf("status counts are the whole dashboard's, section counts the filtered page's: %+v", v)
	}
	v = newDashView(d, statuses, "", "down")
	var names []string
	for _, g := range v.Groups {
		for _, a := range g.Apps {
			names = append(names, a.Name)
		}
		for _, it := range g.Items {
			names = append(names, it.Name)
		}
	}
	if strings.Join(names, ",") != "ledger,certs" {
		t.Errorf("status down: %v", names)
	}
	if v = newDashView(d, statuses, "", "sideways"); v.Status != "" || v.Shown != 4 {
		t.Errorf("an unknown status is no filter: %q, %d shown", v.Status, v.Shown)
	}
	if filterURL("tag", "gitops", "") != "/?tag=gitops" || filterURL("tag", "gitops", "gitops") != "/" || filterURL("tag", "a b&c", "") != "/?tag=a+b%26c" {
		t.Error("filterURL")
	}
}

func TestAnchor(t *testing.T) {
	for in, want := range map[string]string{"Storage and Backup": "g-storage-and-backup", "  Cluster / Admin ": "g-cluster-admin", "Apps": "g-apps", "★": "g-"} {
		if got := anchor(in); got != want {
			t.Errorf("anchor(%q) = %q, want %q", in, got, want)
		}
	}
	d := &dashboard.Dashboard{Groups: []dashboard.Group{
		{Name: "A&B", Entries: []dashboard.Entry{{ID: "x", Name: "x", Rows: []dashboard.Row{{Kind: "open", URLs: map[string]string{"": "https://x.example.internal"}}}}}},
		{Name: "A B", Entries: []dashboard.Entry{{ID: "y", Name: "y", Rows: []dashboard.Row{{Kind: "open", URLs: map[string]string{"": "https://y.example.internal"}}}}}},
	}}
	if v := newDashView(d, nil, "", ""); v.Groups[0].ID == v.Groups[1].ID {
		t.Errorf("two groups share an id: %s", v.Groups[0].ID)
	}
}

// the page: sidebar filters, the rows the keyboard moves between, status for screen readers, the filter's line
func TestDashboardPage(t *testing.T) {
	s, _ := newServer(t)
	s.opts.Status = statuses
	body := get(t, s, "/").Body.String()
	for _, want := range []string{
		`href="/?status=down"`, `<span class="l"><span class="dot down" aria-hidden="true"></span>2 down</span>`,
		`href="#g-apps">Apps<span class="n">2</span>`, `href="/?tag=gitops"`,
		`<tr data-row tabindex="-1">`, `<th scope="col">staging</th>`,
		`data-rid="ledger|staging|admin"`, `data-rid="certs"`,
		`<span id="st-ledger--staging" class="st" hx-swap-oob="true"><span class="dot down" role="img" aria-label="down" title="down - HTTP 503 at 14:02:03"></span></span><span id="st-ledger--staging-dl" class="state" hx-swap-oob="true">Down</span>`,
		// down: why, not a version that may no longer be what runs; up: the version
		`<span id="st-ledger--staging-v" class="note" hx-swap-oob="true" title="HTTP 503">HTTP 503</span>`,
		`<span id="st-ledger--prod-v" class="note" hx-swap-oob="true" title="v0.6.0">v0.6.0</span>`,
		`<span id="st-deploys-dl" class="down-label" hx-swap-oob="true"></span>`,
		`hx-get="/status" hx-trigger="poll" hx-include="#status-ids" hx-swap="none" data-every="15"`,
		`<input type="hidden" id="status-ids" name="ids" value="deploys status-page ledger certs">`,
		`<script src="/static/vendor/htmx-2.0.11.min.js" defer></script>`, `"allowEval":false`,
		`<div class="li-links"><a href="https://graphs.example.internal/d/deploys" data-rid="deploys||dashboard" data-label="Deploys · dashboard">dashboard</a>`,
		`id="recent" hidden`, `id="pinned" hidden`,
		`<h1 class="sr-only">Example Lab</h1>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	if strings.Contains(body, `<th scope="col">Links</th>`) {
		t.Error("no app in the test config has links, so there is no Links column")
	}
	// UAT 1.7: the examples' ledger has links, in its Links column
	ex, _ := newServerWith(t, "../../examples/config/binnacle.yaml")
	exBody := get(t, ex, "/").Body.String()
	for _, want := range []string{`<th scope="col">Links</th>`, `data-rid="ledger||dashboard"`, `data-rid="ledger||repo"`} {
		if !strings.Contains(exBody, want) {
			t.Errorf("the examples' page lacks %s", want)
		}
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/?tag=gitops", nil))
	filtered := w.Body.String()
	if !strings.Contains(filtered, `Showing 1 entry tagged <b>gitops</b>`) || !strings.Contains(filtered, `class="on" href="/" aria-current="true">gitops`) || strings.Contains(filtered, "ledger") && strings.Contains(filtered, `data-rid="ledger|dev"`) {
		t.Errorf("the tag filter's page is wrong")
	}
}

// UAT 1.13 (the page's half): the polled update holds the sidebar's counts and the statuses of the entries the page
// named, each by its id, and nothing else
func TestStatusPart(t *testing.T) {
	s, _ := newServer(t)
	s.opts.Status = statuses
	w := get(t, s, "/status?status=down&ids=ledger")
	part := w.Body.String()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("/status: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	for _, want := range []string{
		`<nav id="status-nav" class="status-nav"`, `class="bad on" href="/" aria-current="true">`, // the filter stays on
		`id="st-ledger--dev"`, `id="st-ledger--staging"`, `id="st-ledger--prod"`, `id="st-ledger--staging-dl" class="state" hx-swap-oob="true">Down</span><span id="st-ledger--staging-v" class="note" hx-swap-oob="true" title="HTTP 503">HTTP 503</span>`,
	} {
		if !strings.Contains(part, want) {
			t.Errorf("the update lacks %s", want)
		}
	}
	for _, not := range []string{"st-certs", "st-deploys", "<html", "<main", "Open"} {
		if strings.Contains(part, not) {
			t.Errorf("the update holds %s", not)
		}
	}
	if w := get(t, s, "/static/vendor/htmx-2.0.11.min.js"); w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("htmx: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
}

// the top bar says how many are down on every page, its popover names them, and the polled update carries both
func TestHealth(t *testing.T) {
	s, _ := newServer(t)
	s.opts.Status = statuses
	for _, path := range []string{"/", "/settings", "/nope", "/status?ids=ledger", "/status"} {
		body := get(t, s, path).Body.String()
		for _, want := range []string{`id="health" class="health" hx-swap-oob="true"`, `>2<span class="h-d"> down</span>`, "2 links are down", `data-rid="certs"`, `data-rid="ledger|staging"`, `<span class="why">HTTP 503</span>`, `<a href="/?status=down">Show them on the dashboard</a>`, "<dd>14:02:03</dd>", "<dd>every 30s</dd>"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
	}
	// a page with no links on it gets nothing it has no place for, and the page kept for offline claims nothing
	if body := get(t, s, "/status").Body.String(); strings.Contains(body, "status-nav") || strings.Contains(body, `id="st-`) {
		t.Error("the update for a page without links holds the dashboard's parts")
	}
	if body := get(t, s, "/offline").Body.String(); strings.Contains(body, "health-btn") {
		t.Error("the offline page shows a status")
	}
	// "everything" is only said once every link has answered
	s.opts.Status = fakeStatuses{"https://deploys.example.internal": StateUp}
	if body := get(t, s, "/").Body.String(); strings.Contains(body, "Everything is up") || strings.Contains(body, "All up") || !strings.Contains(body, "1 up so far, 4 still to answer") {
		t.Error("the line claims more than has been checked")
	}
	v := newDashView(loadGood(t), fakeStatuses{}, "", "")
	if v.Downs != nil || v.LastCheck != "" {
		t.Errorf("nothing is down, or checked: %+v %q", v.Downs, v.LastCheck)
	}
	for d, want := range map[time.Duration]string{30 * time.Second: "30s", 5 * time.Minute: "5m", time.Hour: "1h", 90 * time.Second: "1m30s"} {
		if got := shortDuration(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

// the config's subtitle is under the title on every page, escaped, and nothing is there without one
func TestSubtitle(t *testing.T) {
	serve := func(config string) *Server {
		path := filepath.Join(t.TempDir(), "binnacle.yaml")
		if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		s, _ := newServerWith(t, path)
		return s
	}
	with, without := serve("title: Example Lab\nsubtitle: Links <and> notes\n"), serve("title: Example Lab\n")
	for _, path := range []string{"/", "/settings"} {
		if b := get(t, with, path).Body.String(); !strings.Contains(b, `<span class="b-sub">Links &lt;and&gt; notes</span>`) {
			t.Errorf("%s: no subtitle", path)
		}
		if b := get(t, without, path).Body.String(); strings.Contains(b, "b-sub") {
			t.Errorf("%s: an empty subtitle shows", path)
		}
	}
}

// the top bar links to the pages with icons, and has words as well only when the config asks for them
func TestPageLinks(t *testing.T) {
	const refs = "sources:\n  refs:\n    - name: notes\n      path: /nowhere\n"
	for config, words := range map[string]bool{"": false, "page_links: icons\n": false, "page_links: words\n": true} {
		path := filepath.Join(t.TempDir(), "binnacle.yaml")
		if err := os.WriteFile(path, []byte(config+refs), 0o600); err != nil {
			t.Fatal(err)
		}
		s, _ := newServerWith(t, path)
		b := get(t, s, "/").Body.String()
		if got := strings.Contains(b, `class="nav-words"`); got != words {
			t.Errorf("%q: words in the top bar: got %v, want %v", config, got, words)
		}
		if !strings.Contains(b, `class="icon-btn nav-icon" href="/refs"`) {
			t.Errorf("%q: no icon for the notes", config)
		}
	}
}

// A button is narrow on a phone, so a reason is shortened there.
func TestShortWhy(t *testing.T) {
	for why, want := range map[string]string{
		"HTTP 503": "HTTP 503", "timed out after 3s": "timed out", "connection refused": "refused",
		"no such host": "no host", "certificate not trusted": "bad cert",
	} {
		if got := shortWhy(why); got != want {
			t.Errorf("%q: got %q, want %q", why, got, want)
		}
	}
}

// a single link shows its version beside the dot, on the page and in the polled update, and none while it is down
func TestSingleLinkVersion(t *testing.T) {
	const want = `<span id="st-deploys-v" class="ver" hx-swap-oob="true" title="3.6.7">3.6.7</span>`
	s, _ := newServer(t)
	s.opts.Status = statuses
	for _, path := range []string{"/", "/status?ids=deploys"} {
		if body := get(t, s, path).Body.String(); !strings.Contains(body, want) {
			t.Errorf("%s: no version on the row", path)
		}
	}
	s.opts.Status = fakeStatuses{"https://deploys.example.internal": StateDown}
	if body := get(t, s, "/").Body.String(); !strings.Contains(body, `<span id="st-deploys-v" class="ver" hx-swap-oob="true"></span>`) {
		t.Error("a link that is down still shows a version")
	}
}
