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
		{"application/json", `{"q":"` + strings.Repeat("'a ", 70) + `"}`, 400, "210 characters - 200 is the most"},
	} {
		w, res := postSearch(t, s, tc.ct, tc.body)
		if w.Code != tc.code || !strings.Contains(res.Error, tc.msg) || res.Results == nil {
			t.Errorf("%s %.30s: %d %+v", tc.ct, tc.body, w.Code, res)
		}
	}
	if w := get(t, s, "/search"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /search: %d", w.Code)
	}
	if !strings.Contains(get(t, s, "/metrics").Body.String(), "binnacle_search_duration_seconds_count") {
		t.Error("no binnacle_search_duration_seconds")
	}
	if strings.Contains(logs.String(), "stag") || strings.Contains(logs.String(), "ledger|prod") {
		t.Error("the logs hold the query or the usage")
	}
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }
