package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/beacons"
)

// Describer reads the title and description of a page on the internet - *beacons.Fetcher.
type Describer interface {
	Fetch(ctx context.Context, addr string) (title, description string, err error)
}

const beaconsPerPage = 50

// beaconsView is the beacons page: the newest first, cut into pages, under the tag in the URL.
type beaconsView struct {
	List   []beacons.Beacon
	All    int // with or without the tag
	Tag    string
	Tags   []tagCount
	Text   string // what the phone's Share menu sent, for the box
	Newer  string // the pages either side; "" = there is none
	Older  string
	Titles bool // whether titles are fetched
	Year   int
}

// beaconRoutes adds the beacons' pages, when there is somewhere to keep them. Anything that changes one is refused when
// another site's page sends it.
func (s *Server) beaconRoutes(mux *http.ServeMux) {
	if s.opts.Beacons == nil {
		return
	}
	change := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, http.NewCrossOriginProtection().Handler(h))
	}
	mux.HandleFunc("GET /beacons", s.beaconsPage)
	mux.HandleFunc("GET /beacons/export.json", s.beaconExport)
	change("POST /beacons", s.beaconAdd)
	change("POST /beacons/import", s.beaconImport)
	change("PUT /beacons/{id}", s.beaconEdit)
	change("DELETE /beacons/{id}", s.beaconDelete)
	change("POST /beacons/{id}/restore", s.beaconRestore)
	change("DELETE /beacons", s.beaconPurge)
}

func (s *Server) beaconsPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list := s.opts.Beacons.List()
	v := &beaconsView{All: len(list), Tag: strings.ToLower(q.Get("tag")), Titles: s.opts.Titles != nil, Year: time.Now().Year()}
	counts := map[string]int{}
	for _, b := range list {
		for _, t := range b.Tags() {
			counts[t]++
		}
	}
	for t, n := range counts {
		v.Tags = append(v.Tags, tagCount{Name: t, Count: n, On: t == v.Tag})
	}
	slices.SortFunc(v.Tags, func(a, b tagCount) int { return strings.Compare(a.Name, b.Name) })
	if v.Tag != "" {
		list = slices.DeleteFunc(list, func(b beacons.Beacon) bool { return !slices.Contains(b.Tags(), v.Tag) })
	}
	last := max(1, (len(list)+beaconsPerPage-1)/beaconsPerPage)
	n, _ := strconv.Atoi(q.Get("page"))
	n = min(max(n, 1), last)
	at := func(page int) string {
		u := url.Values{}
		if v.Tag != "" {
			u.Set("tag", v.Tag)
		}
		if page > 1 {
			u.Set("page", strconv.Itoa(page))
		}
		return strings.TrimSuffix("/beacons?"+u.Encode(), "?")
	}
	if n > 1 {
		v.Newer = at(n - 1)
	}
	if n < last {
		v.Older = at(n + 1)
	}
	v.List = list[(n-1)*beaconsPerPage : min(n*beaconsPerPage, len(list))]
	// Chrome on Android sends a shared page's address as the text, and other apps as a part of it
	v.Text = strings.TrimSpace(q.Get("url") + "\n" + q.Get("text"))
	if v.Text != "" {
		w.Header().Set("Referrer-Policy", "no-referrer")
	}
	p := s.page("Beacons")
	p.Beacons = v
	s.render(w, "beacons", p)
}

// beaconAnswer is a beacon as the page's script reads it.
type beaconAnswer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Exists bool   `json:"exists,omitempty"` // it was saved already, and hasn't been changed
	When   string `json:"when,omitempty"`   // then when that was
}

// beaconAdd saves first and asks the page for its title after, so a slow site can't lose an address.
func (s *Server) beaconAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if !beaconRequest(w, r, &req) {
		return
	}
	b, err := s.opts.Beacons.Add(req.Text)
	if errors.Is(err, beacons.ErrExists) {
		writeJSON(w, beaconAnswer{ID: b.ID, Name: b.Name(), Exists: true, When: b.Created.Local().Format("2 January 2006")})
		return
	}
	if err != nil {
		s.beaconFailed(w, err)
		return
	}
	if s.opts.Titles != nil {
		// goes on if the browser leaves: the fetcher has its own time limit
		title, desc, err := s.opts.Titles.Fetch(context.WithoutCancel(r.Context()), b.URL)
		if err != nil {
			s.opts.Log.Info("a beacon's page gave no title") // without the address or the error, which holds it
		} else if d, err := s.opts.Beacons.Describe(b.ID, title, desc); err == nil {
			b = d
		} else if !errors.Is(err, beacons.ErrNotFound) { // deleted meanwhile
			s.opts.Log.Error("beacons", "error", err.Error())
		}
	}
	writeJSON(w, beaconAnswer{ID: b.ID, Name: b.Name()})
}

func (s *Server) beaconEdit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version     string `json:"version"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Note        string `json:"note"`
	}
	if !beaconRequest(w, r, &req) {
		return
	}
	b, err := s.opts.Beacons.Edit(r.PathValue("id"), req.Version, req.Title, req.Description, req.Note)
	if err != nil {
		s.beaconFailed(w, err)
		return
	}
	writeJSON(w, beaconAnswer{ID: b.ID, Name: b.Name()})
}

func (s *Server) beaconDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Beacons.Delete(r.PathValue("id")); err != nil {
		s.beaconFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) beaconRestore(w http.ResponseWriter, r *http.Request) {
	b, err := s.opts.Beacons.Restore(r.PathValue("id"))
	if err != nil {
		s.beaconFailed(w, err)
		return
	}
	writeJSON(w, beaconAnswer{ID: b.ID, Name: b.Name()})
}

func (s *Server) beaconPurge(w http.ResponseWriter, _ *http.Request) {
	if err := s.opts.Beacons.Purge(); err != nil {
		s.beaconFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) beaconExport(w http.ResponseWriter, _ *http.Request) {
	b, err := s.opts.Beacons.Export()
	if err != nil {
		s.beaconFailed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="binnacle-beacons-`+time.Now().Format(time.DateOnly)+`.json"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func (s *Server) beaconImport(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, beacons.MaxFile))
	if tooBig := new(http.MaxBytesError); errors.As(err, &tooBig) {
		searchError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the file is over %d MB", beacons.MaxFile>>20))
		return
	}
	if err != nil {
		searchError(w, http.StatusBadRequest, "the file didn't all arrive")
		return
	}
	added, same, err := s.opts.Beacons.Import(b)
	if err != nil {
		s.beaconFailed(w, err)
		return
	}
	writeJSON(w, map[string]int{"added": added, "same": same})
}

func beaconRequest(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(into); err != nil {
		searchError(w, http.StatusBadRequest, "the request isn't valid JSON, or is too long")
		return false
	}
	return true
}

// beaconFailed answers with what went wrong. Only a fault of the server's own is logged, and never an address.
func (s *Server) beaconFailed(w http.ResponseWriter, err error) {
	for e, code := range map[error]int{
		beacons.ErrNoURL: http.StatusUnprocessableEntity, beacons.ErrURL: http.StatusUnprocessableEntity, beacons.ErrNote: http.StatusRequestEntityTooLarge, beacons.ErrFile: http.StatusUnprocessableEntity,
		beacons.ErrNotFound: http.StatusNotFound, beacons.ErrClash: http.StatusConflict, beacons.ErrExists: http.StatusConflict, beacons.ErrFull: http.StatusConflict,
	} {
		if errors.Is(err, e) {
			searchError(w, code, err.Error())
			return
		}
	}
	s.opts.Log.Error("beacons", "error", err.Error())
	searchError(w, http.StatusInternalServerError, "binnacle couldn't write to the beacons' folder - its logs say why")
}
