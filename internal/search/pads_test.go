package search

import (
	"slices"
	"testing"
	"time"

	"github.com/adegoodyer/binnacle/internal/refs"
)

// UAT 4.6: pads are found by name and by the lines inside them.
func TestPads(t *testing.T) {
	files := []*refs.File{
		Pad("scratch", "\n\nbuy milk\nkubectl get pods -n demo\n# not a heading that splits the pad\nkubectl logs demo"),
		Pad("today", "ring the plumber\nmilk again"),
		Pad("empty", ""),
	}
	find := func(q string, usage map[string]Usage) []Ref { return Pads(files, q, usage, time.Now(), 0) }
	names := func(rs []Ref) (out []string) {
		for _, r := range rs {
			out = append(out, r.File.Path)
		}
		return out
	}
	for q, want := range map[string][]string{
		"":              {"scratch", "today", "empty"},
		"!plumber":      {"scratch", "empty"},
		"tod":           {"today"},
		"MILK":          {"scratch", "today"},
		"milk kubectl":  {"scratch"}, // on different lines
		"scratch logs":  {"scratch"}, // the name and a line
		"milk !plumber": {"scratch"},
		"nothing":       nil,
	} {
		if got := names(find(q, nil)); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
	if r := find("kubectl", nil)[0]; r.RID != "pad:scratch" || r.Line != 4 || r.Text != "kubectl get pods -n demo" || !slices.Equal(r.Matches, []int{4, 6}) {
		t.Errorf("lines: %+v", r)
	}
	if r := find("scratch", nil)[0]; r.Line != 0 || r.Matches != nil || r.Text != "buy milk" {
		t.Errorf("a match on the name alone: %+v", r)
	}
	if r := find("empty", nil)[0]; r.Text != "" {
		t.Errorf("an empty pad: %+v", r)
	}
	used := map[string]Usage{"pad:today": {Score: 20, Last: time.Now()}}
	if got := names(find("milk", used)); got[0] != "today" {
		t.Errorf("the pad used most comes first: %v", got)
	}
	if got := names(find("", used)); got[0] != "scratch" {
		t.Errorf("the full list keeps its order: %v", got)
	}
	if got := Pads(files, "", nil, time.Now(), 2); len(got) != 2 {
		t.Errorf("the limit: %d", len(got))
	}
}
