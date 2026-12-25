package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func postSearch(t *testing.T, s *Server, contentType, body string) (*httptest.ResponseRecorder, searchResponse) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/search", strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	s.Handler().ServeHTTP(w, r)
	var res searchResponse
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	return w, res
}

// UAT 1.17 through the endpoint, usage reordering the results, and the refusals
func TestSearchEndpoint(t *testing.T) {
	s, logs := newServerWith(t, "../../examples/config/binnacle.yaml")
	w, res := postSearch(t, s, "application/json", `{"q":"led stag adm"}`)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || len(res.Results) == 0 {
		t.Fatalf("search: %d %s", w.Code, w.Body.String())
	}
	first := res.Results[0]
	if first.RID != "ledger|staging|admin" || strings.Join(first.Label, " · ") != "ledger · staging · admin" ||
		first.URL != "https://ledger.staging.example.internal/admin" || first.Icon.Src != "/icons/ledger.svg" || first.Kind != "link" {
		t.Errorf("first result: %+v", first)
	}

	now := time.Now().UnixMilli()
	_, res = postSearch(t, s, "application/json; charset=utf-8", `{"q":"ledger","usage":{"ledger|prod":{"score":5,"last":`+jsonInt(now)+`}}}`)
	if len(res.Results) == 0 || res.Results[0].RID != "ledger|prod" {
		t.Errorf("usage should put ledger's prod first: %+v", res.Results)
	}

	for _, tc := range []struct {
		ct, body string
		code     int
		msg      string
	}{
		{"text/plain", `{"q":"x"}`, 415, "application/json"},
		{"application/json", `{"q":`, 400, "isn't valid JSON"},
		{"application/json", `{"q":"` + strings.Repeat("a", 65<<10) + `"}`, 413, "over 64 KB"},
		{"application/json", `{"q":"x"}` + strings.Repeat(" ", 65<<10), 413, "over 64 KB"},
		{"application/json", `{"q":"` + strings.Repeat("'a ", 70) + `"}`, 400, "210 characters - 200 is the most"},
	} {
		w, res := postSearch(t, s, tc.ct, tc.body)
		if w.Code != tc.code || !strings.Contains(res.Error, tc.msg) || res.Results == nil {
			t.Errorf("%s %.30s: %d %+v", tc.ct, tc.body, w.Code, res)
		}
	}
	if w := get(t, s, "/search"); w.Code != http.StatusNotFound {
		t.Errorf("GET /search is no page: %d", w.Code)
	}
	if !strings.Contains(get(t, s, "/metrics").Body.String(), "binnacle_search_duration_seconds_count") {
		t.Error("no binnacle_search_duration_seconds")
	}
	if strings.Contains(logs.String(), "stag") || strings.Contains(logs.String(), "ledger|prod") {
		t.Error("the logs hold the query or the usage")
	}
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }

// UAT 1.20 and 1.21 on the server's side: a key with a search: offers a hand-off with the rest of the query, the
// web search comes with a query when search.web is set, and the prefixes pick a kind
func TestSearchExtras(t *testing.T) {
	s, _ := newServerWith(t, "../../examples/config/binnacle.yaml")
	_, res := postSearch(t, s, "application/json", `{"q":"dep billing app"}`)
	if h := res.Handoff; h == nil || h.Name != "Deploys" || h.Rest != "billing app" || !strings.Contains(h.Template, "{q}") || h.Icon.Src == "" {
		t.Errorf("hand-off: %+v", res.Handoff)
	}
	if !strings.Contains(res.Web, "{q}") {
		t.Errorf("web search: %q", res.Web)
	}
	if _, res := postSearch(t, s, "application/json", `{"q":"dep"}`); res.Handoff != nil {
		t.Error("a key alone, with nothing to search for, isn't a hand-off")
	}
	if _, res := postSearch(t, s, "application/json", `{"q":"@led stag adm"}`); len(res.Results) == 0 || res.Results[0].RID != "ledger|staging|admin" || res.Web != "" {
		t.Errorf("@ narrows to links, without the web: %+v", res)
	}
	for _, q := range []string{"! scratch", "!"} {
		if _, res := postSearch(t, s, "application/json", `{"q":"`+q+`"}`); len(res.Results) != 0 || !strings.Contains(res.Note, "no pads") {
			t.Errorf("%q: %+v", q, res)
		}
	}
	if _, res := postSearch(t, s, "application/json", `{"q":"#rebase"}`); len(res.Results) != 0 || !strings.Contains(res.Note, "no notes") {
		t.Errorf("# with no notes set up: %+v", res)
	}
	if _, res := postSearch(t, s, "application/json", `{"q":"ledger !prod"}`); len(res.Results) == 0 || res.Note != "" {
		t.Errorf("!word still excludes: %+v", res)
	}
	_, res = postSearch(t, s, "application/json", `{"q":"led stag"}`)
	if res.Results[0].State != StateChecking || res.Results[0].Where != "key led · ledger.staging.example.internal" {
		t.Errorf("a cell's status and address: %+v", res.Results[0])
	}
	// an empty query is the recently used list, at most eight, most recent first
	usage := `{"q":"","usage":{`
	for i, rid := range []string{"deploys", "registry", "secrets", "graphs", "logs", "files", "backups", "ledger|dev", "ledger|prod"} {
		if i > 0 {
			usage += ","
		}
		usage += `"` + rid + `":{"score":1,"last":` + jsonInt(int64(1_700_000_000_000+i*1000)) + `}`
	}
	_, res = postSearch(t, s, "application/json", usage+`}}`)
	if len(res.Results) != 8 || res.Results[0].RID != "ledger|prod" || res.Web != "" {
		t.Errorf("recently used: %d results, first %+v, web %q", len(res.Results), res.Results[0], res.Web)
	}
}

// UAT 1.16 (the page's half): every page has the palette and a button that opens it, the input a combobox over a
// listbox of results
func TestPaletteMarkup(t *testing.T) {
	s, _ := newServer(t)
	for _, path := range []string{"/", "/settings", "/licences"} {
		body := get(t, s, path).Body.String()
		for _, want := range []string{
			`<dialog id="palette" class="palette" aria-label="Search" data-notes="Notes">`,
			`<input id="p-q" type="text" role="combobox" aria-expanded="true" aria-controls="p-list"`,
			`<div class="p-body" id="p-list" role="listbox" aria-label="Results">`,
			`data-action="palette" aria-keyshortcuts="Control+K /"`, `aria-label="Search">`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
	}
}
