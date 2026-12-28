package http

import (
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/adegoodyer/binnacle/internal/refs"
	"github.com/adegoodyer/binnacle/internal/render"
)

// maxImage is the biggest picture served from a notes folder.
const maxImage = 20 << 20

// imageTypes are the only files served from a notes folder as they are.
var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml",
}

// noteView is a note's page.
type noteView struct {
	Source, Path, Title string
	Commit, At          string
	Edit, EditOn        string // the edit link, and the site it is on when that is GitHub or GitLab
	HTML                template.HTML
	TOC                 []render.Heading
	Pages               int
}

// notesFolder is a source on the list of notes.
type notesFolder struct {
	Name, Commit, At string
	Files            int
	Pages            []noteLink
	Missing          bool // its folder can't be read yet
}

type noteLink struct{ Name, Path, URL string }

// ID is what a star on the note is kept under. An entry's id is a slug, so the two never clash.
func (n noteLink) ID() string { return n.URL }

func (s *Server) noteSource(name string) *refs.Source {
	if s.opts.Notes == nil {
		return nil
	}
	for _, src := range s.opts.Notes.Current().Sources {
		if src.Name == name {
			return src
		}
	}
	return nil
}

func shortCommit(c string) string { return c[:min(8, len(c))] }

const noteTime = "2 Jan 15:04"

// noteList is every source's pages.
func (s *Server) noteList(w http.ResponseWriter, _ *http.Request) {
	p := s.page("")
	p.Title = p.NotesName
	for _, rs := range p.Dash.Refs {
		f := notesFolder{Name: rs.Name, Missing: true}
		if src := s.noteSource(rs.Name); src != nil {
			f = notesFolder{Name: rs.Name, Commit: shortCommit(src.Commit), At: src.IndexedAt.Format(noteTime), Files: len(src.Files)}
			for _, n := range src.Pages() {
				f.Pages = append(f.Pages, noteLink{Name: n.Title, Path: n.Path, URL: refURL(n)})
			}
		}
		p.Folders = append(p.Folders, f)
	}
	s.render(w, "notes", p)
}

func (s *Server) notePage(w http.ResponseWriter, r *http.Request) {
	s.showNote(w, r, r.PathValue("path"))
}

func (s *Server) showNote(w http.ResponseWriter, r *http.Request, name string) {
	src := s.noteSource(r.PathValue("source"))
	if src == nil {
		s.notFound(w, r)
		return
	}
	f := src.File(name)
	if f == nil {
		s.notFound(w, r)
		return
	}
	out, err := render.Note(f, noteLinks(src))
	if err != nil {
		s.opts.Log.Error("render a note", "source", src.Name) // not the error, which could quote the note
		s.serverError(w)
		return
	}
	p := s.page(f.Title)
	v := &noteView{Source: src.Name, Path: f.Path, Title: f.Title, Commit: shortCommit(src.Commit), At: src.IndexedAt.Format(noteTime),
		HTML: out.HTML, TOC: out.TOC, Pages: len(src.Pages())}
	v.Edit = editURL(src, f.Path)
	if u, err := url.Parse(v.Edit); err == nil {
		switch u.Hostname() {
		case "github.com":
			v.EditOn = "GitHub"
		case "gitlab.com":
			v.EditOn = "GitLab"
		}
	}
	p.Note = v
	s.render(w, "note", p)
}

// editURL is the source's edit template with a file's path in it, "" when it has none.
func editURL(src *refs.Source, p string) string {
	if src.Edit == "" {
		return ""
	}
	return strings.ReplaceAll(src.Edit, "{path}", (&url.URL{Path: p}).EscapedPath())
}

func noteLinks(src *refs.Source) render.Links {
	return render.Links{
		Note: func(p string) string {
			if f := src.File(p); f != nil {
				return refURL(f)
			}
			return ""
		},
		Image: func(p string) string {
			if imageTypes[strings.ToLower(path.Ext(p))] == "" || hidden(p) {
				return ""
			}
			return (&url.URL{Path: "/refs/" + src.Name + "/raw/" + p}).EscapedPath()
		},
		Other: func(p string) string { return editURL(src, p) },
	}
}

// hidden says whether any part of a path starts with a dot, as .git does.
func hidden(p string) bool {
	return strings.HasPrefix(p, ".") || strings.Contains(p, "/.")
}

// noteImage serves a picture from a notes folder. os.OpenInRoot keeps it inside the folder, links included, and an SVG
// opened on its own gets the policy that stops its scripts.
func (s *Server) noteImage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("path")
	kind := imageTypes[strings.ToLower(path.Ext(name))]
	if kind == "" {
		s.showNote(w, r, "raw/"+name) // a note in a folder that is itself called raw
		return
	}
	src := s.noteSource(r.PathValue("source"))
	if src == nil || hidden(name) || !filepath.IsLocal(filepath.FromSlash(name)) {
		http.NotFound(w, r)
		return
	}
	f, err := os.OpenInRoot(src.Root, filepath.FromSlash(name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxImage {
		http.NotFound(w, r)
		return
	}
	iconHeaders(w)
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", info.ModTime(), io.ReadSeeker(f))
}
