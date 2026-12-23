package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
)

const manifestPath = "static/dist/manifest.json"

// assets knows the fingerprinted name of each built file - cmd/build's manifest.json.
type assets struct {
	manifest map[string]string
}

func loadAssets(web fs.FS) (*assets, error) {
	b, err := fs.ReadFile(web, manifestPath)
	if err != nil {
		return nil, errors.New("web/static/dist/manifest.json is missing - run task build first (the image build and the release do it)")
	}
	a := &assets{}
	if err := json.Unmarshal(b, &a.manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", manifestPath, err)
	}
	for name, file := range a.manifest {
		if _, err := fs.Stat(web, "static/dist/"+file); err != nil {
			return nil, fmt.Errorf("%s names %s for %s, but it isn't there - run task build", manifestPath, file, name)
		}
	}
	return a, nil
}

// path is the template function {{ asset "app.css" }} - an unknown name fails the render, never a broken link.
func (a *assets) path(name string) (string, error) {
	f, ok := a.manifest[name]
	if !ok {
		return "", fmt.Errorf("asset %q is not in %s", name, manifestPath)
	}
	return "/static/dist/" + f, nil
}

// staticFiles serves web/static with caching to suit each kind of file: the fingerprinted build for a year (a new
// build is a new name), the fonts, the icons and the app's own icons for a week (their names don't change with them), nothing else long. It never lists
// a folder or serves the manifest.
func staticFiles(static fs.FS) http.Handler {
	files := http.StripPrefix("/static/", http.FileServerFS(static))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasSuffix(p, "/") || p == "/"+manifestPath {
			http.NotFound(w, r)
			return
		}
		switch {
		case strings.HasPrefix(p, "/static/dist/"), strings.HasPrefix(p, "/static/vendor/") && strings.HasSuffix(p, ".js"):
			// a vendored script's version is in its name, so a new one is a new name
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		case strings.HasPrefix(p, "/static/fonts/"), strings.HasPrefix(p, "/static/app/"):
			w.Header().Set("Cache-Control", "public, max-age=604800")
		case strings.HasPrefix(p, "/static/icons/"):
			// their names don't change with them either; an SVG opened on its own can't run anything
			w.Header().Set("Cache-Control", "public, max-age=604800")
			iconHeaders(w)
		default:
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
