package http

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/icons"
	"github.com/adegoodyer/binnacle/internal/search"
)

const (
	maxSearchBody = 64 << 10 // a query and 200 usage entries fit in a few kilobytes
	maxUsage      = 200      // usage entries the page sends; more are ignored
	maxResults    = 50
)

// searchRequest is what the palette sends: the query and this device's usage, as kept in the browser.
type searchRequest struct {
	Q     string `json:"q"`
	Usage map[string]struct {
		Score float64 `json:"score"`
		Last  int64   `json:"last"` // milliseconds since 1970, as the page keeps it
	} `json:"usage"`
}

type searchResult struct {
	RID   string     `json:"rid"`
	Kind  string     `json:"kind"`
	Label []string   `json:"label"`
	URL   string     `json:"url"`
	Icon  icons.Icon `json:"icon"`
}

type searchResponse struct {
	Results []searchResult `json:"results"`
	Error   string         `json:"error,omitempty"`
}

// searchIndex keeps the index of the dashboard being served, built again only when the config changes.
type searchIndex struct {
	mu    sync.Mutex
	built *dashboard.Dashboard
	docs  []search.Doc
}

func (si *searchIndex) get(d *dashboard.Dashboard) []search.Doc {
	si.mu.Lock()
	defer si.mu.Unlock()
	if si.built != d {
		si.built, si.docs = d, search.Index(d)
	}
	return si.docs
}

// search answers the palette: POST /search with a JSON body. Nothing is stored or logged from it - the query and the
// usage live only in this request.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() { s.searchDuration.Observe(time.Since(start).Seconds()) }()
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		searchError(w, http.StatusUnsupportedMediaType, "send the query as application/json")
		return
	}
	var req searchRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxSearchBody))
	if err := dec.Decode(&req); err != nil {
		searchError(w, http.StatusBadRequest, "the request isn't valid JSON")
		return
	}
	if n := utf8.RuneCountInString(req.Q); n > search.MaxQuery {
		searchError(w, http.StatusBadRequest, "the query is "+strconv.Itoa(n)+" characters - "+strconv.Itoa(search.MaxQuery)+" is the most")
		return
	}
	usage := make(map[string]search.Usage, min(len(req.Usage), maxUsage))
	for rid, u := range req.Usage {
		if len(usage) == maxUsage {
			break
		}
		if u.Score > 0 && u.Last > 0 {
			usage[rid] = search.Usage{Score: u.Score, Last: time.UnixMilli(u.Last)}
		}
	}
	docs := s.searchIdx.get(s.opts.Config.Current())
	found := search.Search(docs, req.Q, usage, time.Now(), maxResults)
	res := searchResponse{Results: make([]searchResult, len(found))}
	for i, f := range found {
		res.Results[i] = searchResult{RID: f.RID, Kind: f.Kind, Label: f.Label, URL: f.URL, Icon: f.Icon}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(res)
}

func searchError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(searchResponse{Results: []searchResult{}, Error: msg})
}
