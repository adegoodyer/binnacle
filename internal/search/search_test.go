package search

import (
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

func exampleDocs(t *testing.T) []Doc {
	t.Helper()
	d, probs := dashboard.Load("../../examples/config/binnacle.yaml")
	if probs != nil {
		t.Fatal(probs)
	}
	return Index(d)
}

func labels(rs []Result) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = strings.Join(r.Label, " · ")
	}
	return out
}

// the index holds every link on the page, by the ids the page's usage history uses
func TestIndex(t *testing.T) {
	docs := exampleDocs(t)
	byRID := map[string]Doc{}
	for _, d := range docs {
		byRID[d.RID] = d
	}
	for rid, label := range map[string]string{
		"deploys":              "Deploys",
		"ledger|staging":       "ledger · staging",
		"ledger|staging|admin": "ledger · staging · admin",
		"ledger||dashboard":    "ledger · dashboard",
	} {
		if got := strings.Join(byRID[rid].Label, " · "); got != label {
			t.Errorf("%s: %q, want %q", rid, got, label)
		}
	}
	if d := byRID["ledger|staging|admin"]; d.URL != "https://ledger.staging.example.internal/admin" || d.Icon.Src == "" ||
		d.Where != "key led · ledger.staging.example.internal/admin" || d.Check != "" {
		t.Errorf("ledger's staging admin: %+v", d)
	}
	if d := byRID["ledger|staging"]; d.Check == "" || d.Strict != (d.Check != d.URL) {
		t.Errorf("a cell has its status's URL: %+v", d)
	}
}

// UAT 1.17 on the example set: words exact (as substrings), any order, all present; ' fuzzy; ! excludes
func TestMatching(t *testing.T) {
	docs := exampleDocs(t)
	now := time.Now()
	for _, tc := range []struct {
		q     string
		first string
		none  []string // must not be in the results
	}{
		{"led stag adm", "ledger · staging · admin", nil},
		{"adm stag led", "ledger · staging · admin", nil}, // any order
		{"LED STAG ADM", "ledger · staging · admin", nil}, // case
		{"'ldgr stag", "ledger · staging", nil},           // fuzzy
		{"ledger !prod", "ledger · dev", []string{"ledger · prod", "ledger · prod · admin"}},
		{"graphs", "Graphs", nil},
		{"dashboards", "Graphs", nil},                 // the description
		{"example.internal deploys", "Deploys", nil},  // the host
		{"^gra", "Graphs", nil},                       // starts a field
		{"monitoring", "Graphs", []string{"Deploys"}}, // a tag
		{"argo", "Deploys", nil},                      // a keyword, never shown
	} {
		rs := Search(docs, tc.q, nil, now, 50)
		got := labels(rs)
		if len(got) == 0 || got[0] != tc.first {
			t.Errorf("%q: first %v, want %q", tc.q, got, tc.first)
		}
		for _, n := range tc.none {
			for _, g := range got {
				if g == n {
					t.Errorf("%q: %q should be excluded", tc.q, n)
				}
			}
		}
	}
	// every word must appear, and a URL's path is never matched - only its host
	for _, q := range []string{"led stag nope", "admin graphs", "applications"} {
		if rs := Search(docs, q, nil, now, 50); len(rs) != 0 {
			t.Errorf("%q: want nothing, got %v", q, labels(rs))
		}
	}
	// a word in the name beats the same word only in a description
	rs := Search(docs, "logs", nil, now, 50)
	if len(rs) == 0 || rs[0].Label[0] != "Logs" {
		t.Errorf("logs: %v", labels(rs))
	}
}

// UAT 1.19: opened every day this week beats opened every day last month, for the same query; no usage, no boost
func TestUsageRanking(t *testing.T) {
	docs := exampleDocs(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	var week, month Usage
	for i := 6; i >= 0; i-- {
		week = week.Open(now.Add(-time.Duration(i) * 24 * time.Hour))
	}
	for i := 55; i >= 25; i-- {
		month = month.Open(now.Add(-time.Duration(i) * 24 * time.Hour))
	}
	if Boost(week, now) <= Boost(month, now) {
		t.Fatalf("this week's boost %.2f should beat last month's %.2f", Boost(week, now), Boost(month, now))
	}
	// "ledger" matches dev, staging and prod equally; usage decides the order
	usage := map[string]Usage{"ledger|prod": week, "ledger|dev": month}
	got := labels(Search(docs, "ledger", usage, now, 50))
	if got[0] != "ledger · prod" || got[1] != "ledger · dev" {
		t.Errorf("with usage: %v", got[:3])
	}
	if got := labels(Search(docs, "ledger", nil, now, 50)); got[0] != "ledger · dev" {
		t.Errorf("without usage the page's order decides: %v", got[:3])
	}
	// an empty query lists what has been used, most recent first
	if got := labels(Search(docs, "", usage, now, 50)); len(got) != 2 || got[0] != "ledger · prod" {
		t.Errorf("empty query: %v", got)
	}
	if Boost(Usage{}, now) != 0 || Boost(Usage{Score: 1, Last: now.Add(-365 * 24 * time.Hour)}, now) != 0 {
		t.Error("no usage, or usage a year ago, gives no boost")
	}
}

// N.11's budget: the longest query, all fuzzy, over a dashboard ten times the example's size
func TestLongQuery(t *testing.T) {
	docs := exampleDocs(t)
	var big []Doc
	for i := 0; i < 10; i++ {
		big = append(big, docs...)
	}
	q := strings.Repeat("'a ", MaxQuery/3)
	// the best of five, so a busy machine running other tests at the same time doesn't fail it
	best := time.Hour
	for i := 0; i < 5; i++ {
		start := time.Now()
		Search(big, q, nil, time.Now(), 50)
		best = min(best, time.Since(start))
	}
	if budget := 30 * time.Millisecond * raceSlowdown; best > budget {
		t.Errorf("a %d-character fuzzy query took %v, over %v", len(q), best, budget)
	}
}

func TestParse(t *testing.T) {
	ts := parse("Led 'kbr !prod ^gra site$ ! '")
	want := []term{{text: "led"}, {text: "kbr", fuzzy: true}, {text: "prod", not: true}, {text: "gra", prefix: true}, {text: "site", suff: true}}
	if len(ts) != len(want) {
		t.Fatalf("parse: %+v", ts)
	}
	for i := range want {
		if ts[i] != want[i] {
			t.Errorf("term %d: %+v, want %+v", i, ts[i], want[i])
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	d, _ := dashboard.Load("../../examples/config/binnacle.yaml")
	docs := Index(d)
	for b.Loop() {
		Search(docs, "led stag adm", nil, time.Now(), 50)
	}
}
