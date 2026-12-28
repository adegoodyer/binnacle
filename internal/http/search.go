package http

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/icons"
	"github.com/adegoodyer/binnacle/internal/pads"
	"github.com/adegoodyer/binnacle/internal/refs"
	"github.com/adegoodyer/binnacle/internal/render"
	"github.com/adegoodyer/binnacle/internal/search"
)

const (
	maxSearchBody = 64 << 10 // a query and 200 usage entries with long names fit in about half of it
	maxUsage      = 200      // usage entries the page sends; more are ignored
	maxNotes      = 6        // notes shown under the links, for a query with no prefix
	maxPadsShown  = 3        // and pads under the notes
	maxBeacons    = 4        // and beacons under the pads
	maxRecent     = 8        // results for an empty query: the recently used list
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
	Where string     `json:"where"`
	Icon  icons.Icon `json:"icon"`
	State string     `json:"state,omitempty"` // up, down or checking; empty when it has no status
	// a note's or a pad's matching lines, in order, and which of them is the best
	Lines []noteLine `json:"lines,omitempty"`
	Best  int        `json:"best,omitempty"`
}

// noteLine is a line of a note or a pad that matched: where it is, what it says and what copying it gives. A pad found
// by its name shows its first line, with 0 for where: it opens at the top.
type noteLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
	Copy string `json:"copy"`
}

// handoff is an entry whose own search the query can be handed to: the query's first word is its key, and Tab
// in the palette turns the rest into a search of that site.
type handoff struct {
	RID      string     `json:"rid"`
	Name     string     `json:"name"`
	Icon     icons.Icon `json:"icon"`
	Template string     `json:"template"` // the site's search URL, with {q} for the query
	Rest     string     `json:"rest"`     // the query after the key
}

type searchResponse struct {
	Results []searchResult `json:"results"`
	Handoff *handoff       `json:"handoff,omitempty"`
	Web     string         `json:"web,omitempty"`  // search.web, with {q}, when it is set and there is a query
	Note    string         `json:"note,omitempty"` // why a kind of result can't be found yet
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
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSearchBody)).Decode(&req)
	if tooBig := new(http.MaxBytesError); r.ContentLength > maxSearchBody || errors.As(err, &tooBig) {
		searchError(w, http.StatusRequestEntityTooLarge, "the request is over "+strconv.Itoa(maxSearchBody>>10)+" KB, the most a search can be")
		return
	}
	if err != nil {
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
	d := s.opts.Config.Current()
	q, kind := search.Prefix(req.Q)
	res := searchResponse{Results: []searchResult{}}
	switch kind {
	case "pads":
		s.searchPads(&res, q, usage, search.MaxResults)
		writeJSON(w, res)
		return
	case "refs":
		s.searchRefs(&res, d, q, usage, search.MaxResults)
		writeJSON(w, res)
		return
	}
	if kind == "beacons" {
		s.searchBeacons(&res, q, usage, search.MaxResults)
		writeJSON(w, res)
		return
	}
	limit := search.MaxResults
	if strings.TrimSpace(q) == "" {
		limit = maxRecent
	}
	docs := s.searchIdx.get(d)
	for _, f := range search.Search(docs, q, usage, time.Now(), limit) {
		r := searchResult{RID: f.RID, Kind: f.Kind, Label: f.Label, URL: f.URL, Where: f.Where, Icon: f.Icon}
		if f.Check != "" {
			r.State = StateChecking
			if s.opts.Status != nil {
				r.State, _, _ = s.opts.Status.Check(f.Check, f.Strict)
			}
		}
		res.Results = append(res.Results, r)
	}
	// one letter would match nearly every note and pad
	if kind == "" && utf8.RuneCountInString(strings.TrimSpace(q)) > 1 {
		if len(d.Refs) > 0 && s.opts.Notes != nil {
			s.searchRefs(&res, d, q, usage, maxNotes)
		}
		if s.opts.Pads != nil && search.Looking(q) {
			s.searchPads(&res, q, usage, maxPadsShown)
		}
		if s.opts.Beacons != nil && search.Looking(q) {
			s.searchBeacons(&res, q, usage, maxBeacons)
		}
	}
	res.Handoff = findHandoff(d, q)
	// a prefix asks for one kind of result, so the web isn't offered with one
	if d.WebSearch != "" && strings.TrimSpace(q) != "" && kind == "" {
		res.Web = d.WebSearch
	}
	writeJSON(w, res)
}

// searchRefs adds the notes that match.
func (s *Server) searchRefs(res *searchResponse, d *dashboard.Dashboard, q string, usage map[string]search.Usage, limit int) {
	if len(d.Refs) == 0 || s.opts.Notes == nil {
		res.Note = "no notes are set up - sources.refs in the config names their folders"
		return
	}
	// always the first few of the full list, so the same query is in the same order with "#" and in bn
	found := search.Refs(s.opts.Notes.Current(), q, usage, time.Now(), search.MaxResults)
	for _, r := range found[:min(limit, len(found))] {
		label := []string{r.File.Title}
		if h := r.Section.Heading; h != "" && h != r.File.Title {
			label = append(label, h)
		}
		out := searchResult{RID: r.RID, Kind: "ref", Label: label, URL: refURL(r.File), Where: r.File.Path}
		for i, l := range r.Matches {
			if l == r.Line {
				out.Best = i
			}
			out.Lines = append(out.Lines, noteLine{Line: l, Text: shown(r.File, l), Copy: render.Copy(r.File, l)})
		}
		res.Results = append(res.Results, out)
	}
}

// searchPads adds the pads that match, read from their folder each time, so a pad is found as soon as it is saved.
func (s *Server) searchPads(res *searchResponse, q string, usage map[string]search.Usage, limit int) {
	if s.opts.Pads == nil {
		res.Note = "no pads are set up - BINNACLE_DATA_DIR names the folder to keep them in"
		return
	}
	list, err := s.opts.Pads.List()
	if err != nil {
		s.opts.Log.Error("pads", "error", err.Error())
		res.Note = "binnacle couldn't read the pads - its logs say why"
		return
	}
	slices.SortStableFunc(list, func(a, b pads.Pad) int { return b.Modified.Compare(a.Modified) })
	files := make([]*refs.File, len(list))
	for i, p := range list {
		files[i] = search.Pad(p.Name, p.Text)
	}
	for _, r := range search.Pads(files, q, usage, time.Now(), limit) {
		out := searchResult{RID: r.RID, Kind: "pad", Label: []string{r.File.Path}, URL: "/pads/" + r.File.Path}
		for i, l := range r.Matches {
			if l == r.Line {
				out.Best = i
			}
			out.Lines = append(out.Lines, noteLine{Line: l, Text: shown(r.File, l), Copy: render.Copy(r.File, l)})
		}
		if len(out.Lines) == 0 && r.Text != "" {
			out.Lines = []noteLine{{Text: cut(r.Text), Copy: r.Text}}
		}
		res.Results = append(res.Results, out)
	}
}

// searchBeacons adds the beacons that match, or the newest when there is nothing to look for.
func (s *Server) searchBeacons(res *searchResponse, q string, usage map[string]search.Usage, limit int) {
	if s.opts.Beacons == nil {
		res.Note = "no beacons can be saved - BINNACLE_DATA_DIR names the folder to keep them in"
		return
	}
	docs := search.Beacons(s.opts.Beacons.List())
	if search.Looking(q) {
		found := search.Search(docs, q, usage, time.Now(), limit)
		docs = docs[:0:0]
		for _, f := range found {
			docs = append(docs, f.Doc)
		}
	}
	for _, d := range docs[:min(limit, len(docs))] {
		res.Results = append(res.Results, searchResult{RID: d.RID, Kind: d.Kind, Label: d.Label, URL: d.URL, Where: d.Where, Icon: d.Icon})
	}
}

var listMark = regexp.MustCompile(`^([-*+>]|#{1,6}|[0-9]+[.)])\s+(\[[ xX]\]\s+)?`)

// shown is a line as the palette shows it: outside code without its list or heading mark, and never very long.
func shown(f *refs.File, line int) string {
	l := strings.TrimSpace(f.Lines[line-1])
	if !f.Code[line-1] {
		l = listMark.ReplaceAllString(l, "")
	}
	return cut(l)
}

func cut(l string) string {
	if r := []rune(l); len(r) > 240 {
		return string(r[:240]) + "..."
	}
	return l
}

// refURL is a note's page.
func refURL(f *refs.File) string {
	return (&url.URL{Path: "/refs/" + f.Source + "/" + f.Path}).EscapedPath() // a # or ? in a name must not end the path
}

// findHandoff is the entry whose key is the query's first word, when it has a search: and there is more to the query.
func findHandoff(d *dashboard.Dashboard, q string) *handoff {
	words := strings.Fields(q)
	if len(words) < 2 {
		return nil
	}
	for _, e := range d.Entries() {
		if e.Search == "" {
			continue
		}
		for _, k := range e.Keys {
			if strings.EqualFold(k, words[0]) {
				rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimLeft(q, " "), words[0]))
				return &handoff{RID: e.ID, Name: e.Name, Icon: e.Image, Template: e.Search, Rest: rest}
			}
		}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func searchError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(searchResponse{Results: []searchResult{}, Error: msg})
}
