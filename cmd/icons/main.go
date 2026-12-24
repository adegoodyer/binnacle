// Command icons fetches the icons named in web/icons.txt from dashboard-icons at a pinned commit into
// web/static/icons, with the set's licence beside them. Each SVG is checked first: one that could run script or load
// anything from elsewhere is refused, so an icon can only ever draw. The icons are committed - a build never needs
// the network for them.
//
//	go run ./cmd/icons        (after changing web/icons.txt or the commit below)
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The dashboard-icons commit the icons come from - changed by hand, with go run ./cmd/icons after it.
const (
	repo   = "homarr-labs/dashboard-icons"
	commit = "a3b1928ca23eb004d33577c7473474aeb0d58bef"
	outDir = "web/static/icons"
	// a few icons are drawings with embedded images; anything larger is left out of the list instead
	maxSize = 64 * 1024
)

// unsafe matches what an SVG must not hold: script, event handlers, foreign HTML, or anything fetched from elsewhere.
var unsafe = regexp.MustCompile(`(?i)<script|\son[a-z]+\s*=|javascript:|<foreignObject|(?:href|src)\s*=\s*["']\s*(?:https?:|//|data:text)`)

// emptyForeign matches the empty placeholder an Adobe Illustrator export leaves, which draws nothing - removed rather than refusing the icon
var emptyForeign = regexp.MustCompile(`(?i)<foreignObject[^>]*/>`)

var client = &http.Client{Timeout: 30 * time.Second}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "icons:", err)
		os.Exit(1)
	}
}

func run() error {
	f, err := os.Open("web/icons.txt")
	if err != nil {
		return fmt.Errorf("run it from the repository's root: %w", err)
	}
	defer func() { _ = f.Close() }()
	var names []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if n := strings.TrimSpace(sc.Text()); n != "" && !strings.HasPrefix(n, "#") {
			names = append(names, n)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(outDir, "*.svg"))
	for _, o := range old {
		_ = os.Remove(o)
	}
	count := 0
	var refused []string
	for _, n := range names {
		b, err := fetch("svg/" + n + ".svg")
		if err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		if err := write(n, b); err != nil {
			refused = append(refused, err.Error())
			continue
		}
		count++
		// the version for dark backgrounds, when there is one - the page shows it in the dark theme
		lb, err := fetch("svg/" + n + "-light.svg")
		if errors.Is(err, errMissing) {
			// the set has none: an icon that is only dark colours gets one made from it
			if made, ok := lighten(b); ok {
				lb, err = made, nil
			}
		}
		if err != nil && !errors.Is(err, errMissing) {
			return fmt.Errorf("%s-light: %w", n, err)
		}
		if err == nil {
			if err := write(n+"-light", lb); err != nil {
				refused = append(refused, err.Error())
				continue
			}
			count++
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf("leave these out of web/icons.txt:\n  %s", strings.Join(refused, "\n  "))
	}
	lic, err := fetch("LICENSE")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "LICENSE-dashboard-icons.txt"), lic, 0o644); err != nil { //nolint:gosec // public
		return err
	}
	fmt.Printf("%d icons (%d names) from %s at %s\n", count, len(names), repo, commit[:10])
	return nil
}

func write(name string, b []byte) error {
	if len(b) > maxSize {
		return fmt.Errorf("%s: %d bytes, over %d - leave it out of web/icons.txt", name, len(b), maxSize)
	}
	b = emptyForeign.ReplaceAll(b, nil)
	if m := unsafe.Find(b); m != nil {
		return fmt.Errorf("%s: refused - it holds %q", name, m)
	}
	return os.WriteFile(filepath.Join(outDir, name+".svg"), b, 0o644) //nolint:gosec // public assets
}

var errMissing = fmt.Errorf("not in the set")

func fetch(path string) ([]byte, error) {
	res, err := client.Get("https://raw.githubusercontent.com/" + repo + "/" + commit + "/" + path) //nolint:noctx // a build tool, bounded by the client timeout
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound {
		return nil, errMissing
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", path, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxSize+1))
}
