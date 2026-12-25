package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/pads"
	"github.com/adegoodyer/binnacle/internal/refs"
	"github.com/adegoodyer/binnacle/internal/render"
)

// padsView is the pads page: the list, and the pad being edited.
type padsView struct {
	List []pads.Pad
	Open *pads.Pad // nil when there are no pads
	Full bool
	Max  int
}

// padState is a pad as the page's script reads it.
type padState struct {
	Name    string    `json:"name"`
	Text    string    `json:"text"`
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

func state(p pads.Pad) padState {
	return padState{Name: p.Name, Text: p.Text, Version: p.Version, At: p.Modified}
}

// padRoutes adds the pads' pages, when there is somewhere to keep them. Anything that changes a pad is refused when
// another site's page sends it.
func (s *Server) padRoutes(mux *http.ServeMux) {
	if s.opts.Pads == nil {
		return
	}
	change := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, http.NewCrossOriginProtection().Handler(h))
	}
	mux.HandleFunc("GET /pads", s.padsHome)
	mux.HandleFunc("GET /pads/{name}", s.padPage)
	mux.HandleFunc("GET /pads/{name}/state", s.padState)
	change("POST /pads", s.padCreate)
	change("PUT /pads/{name}", s.padSave)
	change("DELETE /pads/{name}", s.padDelete)
	change("POST /pads/restore", s.padRestore)
	change("POST /pads/preview", s.padPreview)
	// a pad's name has no dot, so this can't hide one
	mux.HandleFunc("GET /pads/export.zip", s.padExport)
	change("POST /pads/import", s.padImport)
	change("DELETE /pads", s.padPurge)
}

// padsHome opens the pad changed last.
func (s *Server) padsHome(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Pads.List()
	if err != nil {
		s.padFailed(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if len(list) == 0 {
		s.renderPads(w, list, nil)
		return
	}
	last := slices.MaxFunc(list, func(a, b pads.Pad) int { return a.Modified.Compare(b.Modified) })
	http.Redirect(w, r, "/pads/"+last.Name, http.StatusSeeOther)
}

func (s *Server) padPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.opts.Pads.Get(r.PathValue("name"))
	if errors.Is(err, pads.ErrName) || errors.Is(err, pads.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	list, lerr := s.opts.Pads.List()
	if err = errors.Join(err, lerr); err != nil {
		s.opts.Log.Error("pads", "error", err.Error())
		s.serverError(w)
		return
	}
	s.renderPads(w, list, &p)
}

func (s *Server) renderPads(w http.ResponseWriter, list []pads.Pad, open *pads.Pad) {
	title := "Pads"
	if open != nil {
		title = open.Name
	}
	pg := s.page(title)
	pg.Pads = &padsView{List: list, Open: open, Full: len(list) >= pads.MaxPads, Max: pads.MaxPads}
	s.render(w, "pads", pg)
}

func (s *Server) padState(w http.ResponseWriter, r *http.Request) {
	p, err := s.opts.Pads.Get(r.PathValue("name"))
	if err != nil {
		s.padFailed(w, err)
		return
	}
	s.padAnswer(w, http.StatusOK, state(p))
}

func (s *Server) padCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !padRequest(w, r, &req) {
		return
	}
	p, err := s.opts.Pads.Create(req.Name, "")
	if err != nil {
		s.padFailed(w, err)
		return
	}
	s.padAnswer(w, http.StatusCreated, state(p))
}

// padSave takes the pad's whole text, and If-Match with the version the edit started from. When the pad has changed
// since, the answer is 409 with the pad as it is now, for the page to show beside the text that wasn't saved.
func (s *Server) padSave(w http.ResponseWriter, r *http.Request) {
	version := strings.Trim(r.Header.Get("If-Match"), `"`)
	if version == "" {
		searchError(w, http.StatusPreconditionRequired, "send If-Match with the version the edit started from")
		return
	}
	if r.ContentLength > pads.MaxSize {
		s.padFailed(w, pads.ErrTooLarge)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, pads.MaxSize))
	if tooBig := new(http.MaxBytesError); errors.As(err, &tooBig) {
		s.padFailed(w, pads.ErrTooLarge)
		return
	}
	if err != nil {
		searchError(w, http.StatusBadRequest, "the text didn't all arrive")
		return
	}
	p, err := s.opts.Pads.Save(r.PathValue("name"), strings.ToValidUTF8(string(b), "\uFFFD"), version)
	if errors.Is(err, pads.ErrClash) {
		s.padAnswer(w, http.StatusConflict, state(p))
		return
	}
	if err != nil {
		s.padFailed(w, err)
		return
	}
	s.padAnswer(w, http.StatusOK, state(p))
}

func (s *Server) padDelete(w http.ResponseWriter, r *http.Request) {
	id, err := s.opts.Pads.Delete(r.PathValue("name"))
	if err != nil {
		s.padFailed(w, err)
		return
	}
	s.padAnswer(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Server) padRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !padRequest(w, r, &req) {
		return
	}
	p, err := s.opts.Pads.Restore(req.ID)
	if err != nil {
		s.padFailed(w, err)
		return
	}
	s.padAnswer(w, http.StatusOK, state(p))
}

// padExport sends every pad in a zip.
func (s *Server) padExport(w http.ResponseWriter, _ *http.Request) {
	list, err := s.opts.Pads.List()
	var b bytes.Buffer
	if err == nil {
		err = pads.WriteZip(&b, list)
	}
	if err != nil {
		s.padFailed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="binnacle-pads-`+time.Now().Format(time.DateOnly)+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b.Bytes())
}

// padImport takes a zip as the request's body and answers with what became of each pad in it.
func (s *Server) padImport(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, pads.MaxZip))
	if tooBig := new(http.MaxBytesError); errors.As(err, &tooBig) {
		searchError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the file is over %d MB, more than every pad together can be", pads.MaxZip>>20))
		return
	}
	if err != nil {
		searchError(w, http.StatusBadRequest, "the file didn't all arrive")
		return
	}
	list, err := pads.ReadZip(b)
	if err != nil {
		s.padFailed(w, err)
		return
	}
	done, err := s.opts.Pads.Import(list)
	if err != nil {
		s.padFailed(w, err)
		return
	}
	type pad struct {
		From string `json:"from"`
		Name string `json:"name"`
		Same bool   `json:"same"`
	}
	out := make([]pad, 0, len(done))
	for _, d := range done {
		out = append(out, pad(d))
	}
	s.padAnswer(w, http.StatusOK, map[string][]pad{"pads": out})
}

// padPurge deletes every pad for good, with the trash.
func (s *Server) padPurge(w http.ResponseWriter, _ *http.Request) {
	if err := s.opts.Pads.Purge(); err != nil {
		s.padFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// padPreview renders the text in the editor, saved or not, by the same rules as a note's page.
func (s *Server) padPreview(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, pads.MaxSize))
	if err != nil {
		s.padFailed(w, pads.ErrTooLarge)
		return
	}
	f := refs.Parse("pad.md", strings.ToValidUTF8(string(b), "\uFFFD"))
	f.Title = "" // a pad's first heading is part of its text, where a note's is the page's title
	out, err := render.Note(f, render.Links{})
	if err != nil {
		s.padFailed(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, string(out.HTML))
}

func padRequest(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(into); err != nil {
		searchError(w, http.StatusBadRequest, "the request isn't valid JSON")
		return false
	}
	return true
}

func (s *Server) padAnswer(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if p, ok := v.(padState); ok {
		w.Header().Set("ETag", `"`+p.Version+`"`)
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// padFailed answers with what went wrong. Only a fault of the server's own is logged, and never a pad's text.
func (s *Server) padFailed(w http.ResponseWriter, err error) {
	if errors.Is(err, pads.ErrZip) { // the whole of it, because it says what is wrong with the file
		searchError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	for e, code := range map[error]int{
		pads.ErrName: http.StatusBadRequest, pads.ErrNotFound: http.StatusNotFound, pads.ErrTooLarge: http.StatusRequestEntityTooLarge,
		pads.ErrExists: http.StatusConflict, pads.ErrFull: http.StatusConflict,
	} {
		if errors.Is(err, e) {
			searchError(w, code, e.Error())
			return
		}
	}
	s.opts.Log.Error("pads", "error", err.Error())
	searchError(w, http.StatusInternalServerError, "binnacle couldn't reach the pads' folder - its logs say why")
}
