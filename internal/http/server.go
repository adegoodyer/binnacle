// Package http is binnacle's web server: pages, static assets, health, version and metrics, behind the security
// headers, metrics and logging middleware.
package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/adegoodyer/binnacle/internal/beacons"
	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/icons"
	"github.com/adegoodyer/binnacle/internal/live"
	"github.com/adegoodyer/binnacle/internal/pads"
	"github.com/adegoodyer/binnacle/internal/refs"
	"github.com/adegoodyer/binnacle/internal/version"
	"github.com/adegoodyer/binnacle/web"
)

// Options are what the server needs from its caller.
type Options struct {
	Version version.Info
	Log     *slog.Logger
	Config  Source
	Status  Statuses       // the status checks' results - every checked link shows as checking when nil
	Notes   *refs.Notes    // the notes sources.refs names; none when nil
	Pads    *pads.Store    // the scratch pads; no pads when nil
	Beacons *beacons.Store // nil = there are none
	Titles  Describer      // gives a new beacon its title; nil = nothing is fetched
	// ServiceWorkerOff serves the worker that removes itself, in place of the real one (BINNACLE_SW_OFF)
	ServiceWorkerOff bool
	Web              fs.FS // templates and static files - web.FS when nil
}

// Source is the dashboard being served and what happened to its config - *live.Config.
type Source interface {
	Current() *dashboard.Dashboard
	Status() live.Status
	Collectors() []prometheus.Collector
}

// Server is the app's handler plus the shutdown state /readyz reports.
type Server struct {
	opts         Options
	pages        map[string]*template.Template // each page with the layout
	csp          string
	handler      http.Handler
	shuttingDown atomic.Bool

	requests       *prometheus.CounterVec
	duration       *prometheus.HistogramVec
	searchDuration prometheus.Histogram
	searchIdx      searchIndex
	assets         *assets
	page500        []byte // the 500 page, rendered once at start-up
}

// New parses the embedded templates, computes the CSP from their inline scripts and builds the routes. It fails
// rather than serve a page the CSP would break.
func New(o Options) (*Server, error) {
	if o.Log == nil || o.Config == nil {
		return nil, errors.New("http: no logger or no config")
	}
	if o.Web == nil {
		o.Web = web.FS
	}
	a, err := loadAssets(o.Web)
	if err != nil {
		return nil, err
	}
	pages, err := parsePages(o.Web, template.FuncMap{"asset": a.path, "filter": filterURL})
	if err != nil {
		return nil, err
	}
	hashes, err := scriptHashes(o.Web, "templates")
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(o.Web, "static")
	if err != nil {
		return nil, err
	}

	s := &Server{opts: o, pages: pages, csp: contentSecurityPolicy(hashes), assets: a}
	reg := s.metrics()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /settings", s.settings)
	mux.HandleFunc("GET /licences", s.licences)
	mux.HandleFunc("GET /refs", s.noteList)
	mux.HandleFunc("GET /refs/{source}/{path...}", s.notePage)
	mux.HandleFunc("GET /refs/{source}/raw/{path...}", s.noteImage)
	s.padRoutes(mux)
	s.beaconRoutes(mux)
	mux.HandleFunc("GET /status", s.statusPart)
	mux.HandleFunc("GET /privacy", s.privacy)
	mux.HandleFunc("GET /offline", s.offline)
	mux.HandleFunc("GET /sw.js", s.serviceWorker)
	mux.HandleFunc("GET /manifest.webmanifest", s.webManifest)
	mux.HandleFunc("GET /", s.notFound) // GET only, so a wrong method on a real path is still a 405
	mux.HandleFunc("POST /search", s.search)
	mux.HandleFunc("GET "+icons.LocalPath+"{file}", s.localIcon)
	mux.Handle("GET /static/", staticFiles(static))
	mux.HandleFunc("GET /robots.txt", robots)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("GET /version", s.version)
	mux.HandleFunc("GET /version.json", s.version) // the name deploy tools look for
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))

	s.handler = s.observe(s.headers(compress(mux)))
	// the 500 page, rendered now: a page that fails later must not need the templates to say so
	p500 := s.page("Something went wrong")
	p500.Code, p500.Message = http.StatusInternalServerError, "binnacle couldn't show this page. Try again in a moment; if it keeps happening, its logs say why."
	if b, err := s.execute("error", p500); err == nil {
		s.page500 = b
	} else {
		return nil, err
	}
	return s, nil
}

// Handler is the root handler, middleware included.
func (s *Server) Handler() http.Handler { return s.handler }

// ShutDown makes /readyz answer 503, so the endpoints drop this pod before http.Server.Shutdown starts.
func (s *Server) ShutDown() { s.shuttingDown.Store(true) }

func (s *Server) metrics() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	s.requests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "binnacle_http_requests_total", Help: "Requests by route, method and status code.",
	}, []string{"route", "method", "code"})
	s.duration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "binnacle_http_request_duration_seconds", Help: "Request duration by route.", Buckets: prometheus.DefBuckets,
	}, []string{"route"})
	s.searchDuration = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: "binnacle_search_duration_seconds", Help: "How long each search took on the server.",
		Buckets: []float64{0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1},
	})
	build := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "binnacle_build_info", Help: "The running build - always 1.",
	}, []string{"version", "commit"})
	build.WithLabelValues(s.opts.Version.Release, s.opts.Version.Commit).Set(1)
	reg.MustRegister(s.requests, s.duration, s.searchDuration, build, collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	reg.MustRegister(s.opts.Config.Collectors()...)
	if c, ok := s.opts.Status.(interface{ Collectors() []prometheus.Collector }); ok {
		reg.MustRegister(c.Collectors()...)
	}
	if s.opts.Notes != nil {
		reg.MustRegister(s.opts.Notes.Collectors()...)
	}
	return reg
}

type page struct {
	Title      string // the browser tab's title
	Site       string // the dashboard's title
	Subtitle   string
	Footer     string
	Version    version.Info
	LoadedAt   string // when the config being shown was loaded
	Banner     *banner
	Groups     int
	Entries    int
	Files      int
	Dash       *dashboard.Dashboard
	Code       int           // an error page's status
	Message    string        // an error page's explanation
	FileNames  []string      // the config's files, by name only - Settings > about
	View       *dashView     // the dashboard page's groups, sidebar and filter
	Health     *dashView     // the status in the top bar; nil = the page has none
	Notes      []noteSource  // Settings > about
	Note       *noteView     // a note's page
	Folders    []notesFolder // the list of notes
	HasPads    bool          // whether there are pads, for the button in the top bar
	Titles     bool          // whether a new beacon's page is asked for its title
	HasBeacons bool          // whether there are beacons, for the same
	Finds      string        // what the search looks in: "links, notes and pads"
	NotesName  string        // what the notes are called: their folder's name when there is one folder
	Pads       *padsView     // the pads page
	Beacons    *beaconsView  // the beacons page
	Icons      int           // how many built-in icons there are, for /licences
}

// noteSource is a folder of notes as Settings shows it.
type noteSource struct {
	Name, Commit, At string // At is empty while the folder has never been read
	Files            int
}

// banner says the latest config didn't load and the page shows the last good one.
type banner struct {
	First    string // the first problem
	More     int    // how many others
	LoadedAt string // when the config being shown was loaded
}

func (s *Server) page(title string) page {
	d, st := s.opts.Config.Current(), s.opts.Config.Status()
	p := page{Title: title, Site: d.Title, Subtitle: d.Subtitle, Footer: d.Footer, Version: s.opts.Version, LoadedAt: st.LoadedAt.Format("15:04"),
		Groups: len(d.Groups), Entries: len(d.Entries()), Files: len(d.Files), Dash: d, HasPads: s.opts.Pads != nil, HasBeacons: s.opts.Beacons != nil, Titles: s.opts.Titles != nil}
	name := "notes"
	if len(d.Refs) == 1 {
		name = d.Refs[0].Name
	}
	first, size := utf8.DecodeRuneInString(name)
	p.NotesName = string(unicode.ToUpper(first)) + name[size:]
	p.Finds = "links"
	also := []string{}
	if len(d.Refs) > 0 {
		also = append(also, name)
	}
	if p.HasPads {
		also = append(also, "pads")
	}
	if p.HasBeacons {
		also = append(also, "beacons")
	}
	for i, what := range also {
		if i == len(also)-1 {
			p.Finds += " and " + what
		} else {
			p.Finds += ", " + what
		}
	}
	for _, f := range d.Files {
		p.FileNames = append(p.FileNames, filepath.Base(f)) // the name, not where the server keeps it
	}
	if len(st.Problems) > 0 {
		// the file's name, not its path - the page shouldn't show where the server keeps its config
		pr := st.Problems[0]
		pr.File = filepath.Base(pr.File)
		p.Banner = &banner{First: pr.String(), More: len(st.Problems) - 1, LoadedAt: p.LoadedAt}
	}
	return p
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	p := s.page("Dashboard")
	q := r.URL.Query()
	p.View = newDashView(p.Dash, s.opts.Status, q.Get("tag"), q.Get("status"))
	s.render(w, "index", p)
}

func (s *Server) settings(w http.ResponseWriter, _ *http.Request) {
	p := s.page("Settings")
	if s.opts.Notes != nil {
		read := map[string]*refs.Source{}
		for _, src := range s.opts.Notes.Current().Sources {
			read[src.Name] = src
		}
		for _, rs := range p.Dash.Refs {
			n := noteSource{Name: rs.Name}
			if src := read[rs.Name]; src != nil {
				n.Files, n.Commit, n.At = len(src.Files), shortCommit(src.Commit), src.IndexedAt.Format(noteTime)
			}
			p.Notes = append(p.Notes, n)
		}
	}
	s.render(w, "settings", p)
}

// statusPart is the polled update: the sidebar's counts and the statuses of the entries the page names in ids. Rows
// are picked by the tag filter only, so an entry shown under a status filter keeps being updated after it changes. A
// page that isn't the dashboard sends no ids and gets the top bar's status alone.
func (s *Server) statusPart(w http.ResponseWriter, r *http.Request) {
	p := s.page("Dashboard")
	q := r.URL.Query()
	p.View = newDashView(p.Dash, s.opts.Status, q.Get("tag"), "")
	if st := q.Get("status"); st == StateUp || st == StateDown || st == StateChecking {
		p.View.Status = st
	}
	p.View.Only = map[string]bool{}
	for _, id := range strings.Fields(q.Get("ids")) {
		p.View.Only[id] = true
	}
	part := "status-part"
	if !q.Has("ids") {
		part = "health-part"
	}
	var b bytes.Buffer
	if err := s.pages["index"].ExecuteTemplate(&b, part, p); err != nil {
		s.opts.Log.Error("render", "error", err.Error())
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b.Bytes())
}

func (s *Server) licences(w http.ResponseWriter, _ *http.Request) {
	p := s.page("Licences")
	if set := p.Dash.Icons; set != nil {
		p.Icons = len(set.Builtin())
	}
	s.render(w, "licences", p)
}

// localIcon serves a file from icons_dir - only one the config loaded as an icon, by its exact name, so nothing else
// in the folder can be reached. It is revalidated each time, as the file can change under the same name.
func (s *Server) localIcon(w http.ResponseWriter, r *http.Request) {
	set := s.opts.Config.Current().Icons
	file := ""
	if set != nil {
		file = set.LocalFile(r.PathValue("file"))
	}
	if file == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(file) //nolint:gosec // a name the config loaded from icons_dir, never one from the request
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.Size() > icons.MaxLocalSize {
		http.NotFound(w, r)
		return
	}
	iconHeaders(w)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// iconCSP is the policy for an icon opened on its own: an SVG can hold script, and this stops it running or loading
// anything, whatever the file holds.
const iconCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox"

func iconHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", iconCSP)
}

// parsePages parses each page template with the layout, as a set of its own - every page defines "content".
func parsePages(fsys fs.FS, funcs template.FuncMap) (map[string]*template.Template, error) {
	files, err := fs.Glob(fsys, "templates/*.html")
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{}
	for _, f := range files {
		name := strings.TrimSuffix(path.Base(f), ".html")
		if name == "layout" {
			continue
		}
		t, err := template.New(name).Funcs(funcs).ParseFS(fsys, "templates/layout.html", f)
		if err != nil {
			return nil, err
		}
		pages[name] = t
	}
	return pages, nil
}

// render executes into a buffer first, so a template error is a clean 500 rather than half a page.
func (s *Server) render(w http.ResponseWriter, name string, p page) {
	s.renderStatus(w, name, p, http.StatusOK)
}

// renderStatus renders a page with a status code; a page that fails to render is the 500 page instead.
func (s *Server) renderStatus(w http.ResponseWriter, name string, p page, code int) {
	// the statuses in the top bar, on every page but the offline one, which is kept and shown with no server to ask
	if p.Health = p.View; p.Health == nil && name != "offline" {
		p.Health = newDashView(p.Dash, s.opts.Status, "", "")
		p.Health.PollURL = "/status"
	}
	b, err := s.execute(name, p)
	if err != nil {
		s.opts.Log.Error("render", "error", err.Error())
		s.serverError(w)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

func (s *Server) execute(name string, p page) ([]byte, error) {
	t, ok := s.pages[name]
	if !ok {
		return nil, errors.New("no page " + name)
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, "layout", p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// healthz: the process is up. No dependencies - a liveness probe must not fail because something else did.
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	plain(w)
	_, _ = w.Write([]byte("ok\n"))
}

// readyz: ready for traffic and not shutting down.
func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	plain(w)
	if s.shuttingDown.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("shutting down\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) version(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s.opts.Version)
}

// robots: binnacle is a private start page - nothing in it is for search engines.
func robots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
}

func plain(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
}

// headers sets the security headers on every response, errors and 404s included, so they hold on any path to the
// app - not only behind a proxy that adds its own.
func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", s.csp)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Robots-Tag", "noindex")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// observe counts and logs each request by its route pattern. The log never holds the path's query, the client's
// address or anything typed - only the route, method, status and duration.
func (s *Server) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		status := rec.status
		level := slog.LevelInfo
		switch {
		case r.Context().Err() != nil:
			// the client went away (a closed tab): counted as 499, logged as information - not an outage
			status = 499
		case status >= 500:
			level = slog.LevelError
		}
		d := time.Since(start)
		s.requests.WithLabelValues(route, r.Method, strconv.Itoa(status)).Inc()
		s.duration.WithLabelValues(route).Observe(d.Seconds())
		s.opts.Log.Log(r.Context(), level, "request", "route", route, "method", r.Method, "status", status, "ms", d.Milliseconds())
	})
}

type recorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *recorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer (flushing, deadlines).
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
