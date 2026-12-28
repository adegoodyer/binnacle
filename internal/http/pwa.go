package http

// The installable app (App Factory - Offline): the web manifest, the service worker, and the pages a browser shows
// when the app can't - offline, not found and broken.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"sort"
	"strings"
)

// htmxPath is the vendored htmx the layout loads - the service worker keeps it with the release's own files.
const htmxPath = "/static/vendor/htmx-2.0.11.min.js"

// killWorker is served as /sw.js when BINNACLE_SW_OFF is set: it deletes binnacle's caches, unregisters itself and
// reloads the open pages from the network - the off switch for a worker that misbehaves. A rollback to a release
// without a worker would not remove one.
const killWorker = `// binnacle's service worker is switched off (BINNACLE_SW_OFF): this one removes itself and every cache
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil((async () => {
  for (const k of await caches.keys()) if (k.startsWith("binnacle-")) await caches.delete(k);
  await self.registration.unregister();
  for (const c of await self.clients.matchAll({ type: "window" })) c.navigate(c.url);
})()));
`

// buildID names this release's cache: it changes with the release, the commit or any built file.
func (s *Server) buildID() string {
	files := make([]string, 0, len(s.assets.manifest))
	for _, f := range s.assets.manifest {
		files = append(files, f)
	}
	sort.Strings(files)
	h := sha256.Sum256([]byte(s.opts.Version.Release + "|" + s.opts.Version.Commit + "|" + strings.Join(files, ",")))
	return hex.EncodeToString(h[:6])
}

// serviceWorker is /sw.js: the built worker with this release's constants first, never cached by the browser so a
// new release is found at once.
func (s *Server) serviceWorker(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if s.opts.ServiceWorkerOff {
		_, _ = w.Write([]byte(killWorker))
		return
	}
	body, err := fs.ReadFile(s.opts.Web, "static/dist/"+s.assets.manifest["sw.js"])
	if err != nil {
		s.opts.Log.Error("service worker", "error", err.Error())
		http.Error(w, "no service worker in this build", http.StatusNotFound)
		return
	}
	css, _ := s.assets.path("app.css")
	js, _ := s.assets.path("app.js")
	pre, _ := json.Marshal([]string{"/offline", css, js, htmxPath, "/static/app/icon-192.png"})
	id, _ := json.Marshal(s.buildID())
	_, _ = w.Write([]byte("const BUILD = " + string(id) + ";\nconst PRECACHE = " + string(pre) + ";\n"))
	_, _ = w.Write(body)
}

// webManifest is /manifest.webmanifest: the dashboard's title as the app's name, its icons, standalone.
func (s *Server) webManifest(w http.ResponseWriter, _ *http.Request) {
	d := s.opts.Config.Current()
	type icon struct {
		Src     string `json:"src"`
		Sizes   string `json:"sizes"`
		Type    string `json:"type"`
		Purpose string `json:"purpose,omitempty"`
	}
	m := map[string]any{
		"name":             d.Title,
		"short_name":       d.Title,
		"description":      "A start page: links by environment, their status and a search over them",
		"start_url":        "/",
		"scope":            "/",
		"display":          "standalone",
		"background_color": "#e1e8ea",
		"theme_color":      "#cfdadd",
		"icons": []icon{
			{Src: "/static/app/icon-192.png", Sizes: "192x192", Type: "image/png"},
			{Src: "/static/app/icon-512.png", Sizes: "512x512", Type: "image/png"},
			{Src: "/static/app/icon-maskable-512.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
			{Src: "/static/app/icon.svg", Sizes: "any", Type: "image/svg+xml"},
		},
	}
	if s.opts.Beacons != nil {
		// the installed app is in the phone's Share menu. It opens the beacons page with the address in the box, and saves
		// nothing by itself, so a link on another site can't save anything either
		m["share_target"] = map[string]any{"action": "/beacons", "method": "GET", "params": map[string]string{"text": "text", "url": "url"}}
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	_ = json.NewEncoder(w).Encode(m)
}

func (s *Server) offline(w http.ResponseWriter, _ *http.Request) {
	s.renderStatus(w, "offline", s.page("Offline"), http.StatusOK)
}

func (s *Server) privacy(w http.ResponseWriter, _ *http.Request) {
	s.renderStatus(w, "privacy", s.page("Privacy"), http.StatusOK)
}

// notFound is every path nothing else answers: a designed page, never the server's default.
func (s *Server) notFound(w http.ResponseWriter, _ *http.Request) {
	p := s.page("Not found")
	p.Code, p.Message = http.StatusNotFound, "There's nothing at this address. It may have moved, or the link may be mistyped."
	s.renderStatus(w, "error", p, http.StatusNotFound)
}

// serverError answers a page that failed: the 500 page rendered at start-up, so it can't fail the same way.
func (s *Server) serverError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusInternalServerError)
	if len(s.page500) == 0 {
		_, _ = w.Write([]byte("Something went wrong\n"))
		return
	}
	_, _ = w.Write(s.page500)
}
