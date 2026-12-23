// Command build turns web/ into the assets the binary embeds, with no Node:
//
//   - the CSS from web/tailwind.css, through the Tailwind standalone CLI (downloaded once, checked against its sha256)
//   - the JavaScript from web/ts/app.ts, and the service worker from web/ts/sw.ts, through esbuild's Go API
//
// Each is written as web/static/dist/<name>.<hash>.<ext>, and web/static/dist/manifest.json maps the name to it
// ("app.css": "app.3f9a1c2b4d.css") for the templates' {{ asset "app.css" }}. A new build is a new file name, so
// browsers can keep the files for a year.
//
//	go run ./cmd/build        (task build; the Dockerfile and the release run the same)
//
// TAILWIND=<path> uses a Tailwind CLI already on disk instead of the download.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/evanw/esbuild/pkg/api"
)

// The Tailwind standalone CLI. Bumped by hand, version and checksums together - they are lines of the release's
// sha256sums.txt (https://github.com/tailwindlabs/tailwindcss/releases), which Renovate can't update with the version.
const tailwindVersion = "v4.3.3"

// tailwindSHA256 is the checksum of each build of the CLI, by GOOS/GOARCH, with "-musl" for Alpine.
var tailwindSHA256 = map[string]string{
	"linux/amd64":      "dc61b3ac6b8c9ca874c0cc4c57b2409791a64c5540404ca5f5367360babc313a",
	"linux/amd64-musl": "a04d34ceacc8f52cbe8920ad846cdeb61d3d0021dba32db0d1f77c9d9fad7a6c",
	"linux/arm64":      "55fd0b241214eff3de1e8ee4f22796662f2d2e7a49bcfca7477cfd0bac398195",
	"linux/arm64-musl": "71ea4be79c9de9827545682df3e040053fb535d37c71ed2cfdedf9385a0868e0",
	"darwin/arm64":     "cdf646702987a743464dff4d9c60fd4480d1c1e73dd819a9a67f1078815dce9d",
	"darwin/amd64":     "7922e0953f2110c05976e3bf58f14e643d90427575e766b7d433f5f80cbee7e1",
}

const (
	distDir = "web/static/dist"
	// the performance budget: under 50 KB of first-party JavaScript (gzipped) per page
	jsBudgetGzip = 50 * 1024
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "build:", err)
		os.Exit(1)
	}
}

func run() error {
	if _, err := os.Stat("web/tailwind.css"); err != nil {
		return errors.New("run it from the repository's root (task build) - web/tailwind.css not found")
	}
	tw, err := tailwind()
	if err != nil {
		return err
	}
	css, err := buildCSS(tw)
	if err != nil {
		return err
	}
	js, err := buildJS("web/ts/app.ts")
	if err != nil {
		return err
	}
	if gz := gzipSize(js); gz > jsBudgetGzip {
		return fmt.Errorf("app.js is %d bytes gzipped - over the %d byte budget", gz, jsBudgetGzip)
	}
	// the service worker: the server serves it as /sw.js with the build's constants first
	sw, err := buildJS("web/ts/sw.ts")
	if err != nil {
		return err
	}
	return writeDist(map[string][]byte{"app.css": css, "app.js": js, "sw.js": sw})
}

// tailwind returns the CLI's path: $TAILWIND, or .bin/tailwindcss-<platform>-<version>, downloaded and checked on
// first use.
func tailwind() (string, error) {
	if p := os.Getenv("TAILWIND"); p != "" {
		return p, nil
	}
	key := runtime.GOOS + "/" + runtime.GOARCH
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	osName := map[string]string{"linux": "linux", "darwin": "macos"}[runtime.GOOS]
	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/etc/alpine-release"); err == nil {
			key, arch = key+"-musl", arch+"-musl"
		}
	}
	want, ok := tailwindSHA256[key]
	if !ok || osName == "" {
		return "", fmt.Errorf("no pinned Tailwind CLI for %s - set TAILWIND=<path to tailwindcss %s>", key, tailwindVersion)
	}
	asset := "tailwindcss-" + osName + "-" + arch
	path := filepath.Join(".bin", asset+"-"+tailwindVersion)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	url := "https://github.com/tailwindlabs/tailwindcss/releases/download/" + tailwindVersion + "/" + asset
	fmt.Printf("downloading Tailwind %s (%s)\n", tailwindVersion, asset)
	client := &http.Client{Timeout: 2 * time.Minute}
	res, err := client.Get(url) //nolint:noctx // a one-off download in a build tool, bounded by the client timeout
	if err != nil {
		return "", fmt.Errorf("tailwind download: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tailwind download: %s", res.Status)
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return "", fmt.Errorf("tailwind download: %w", err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != want {
		return "", fmt.Errorf("tailwind %s %s: sha256 %s, want %s - not using it", tailwindVersion, asset, got, want)
	}
	if err := os.MkdirAll(".bin", 0o755); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o755); err != nil { //nolint:gosec // an executable whose checksum we just checked
		return "", err
	}
	return path, os.Rename(tmp, path)
}

func buildCSS(tw string) ([]byte, error) {
	out, err := os.CreateTemp("", "binnacle-*.css")
	if err != nil {
		return nil, err
	}
	_ = out.Close()
	defer func() { _ = os.Remove(out.Name()) }()
	cmd := exec.Command(tw, "--input", "web/tailwind.css", "--output", out.Name(), "--minify") //nolint:noctx // a build step
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("tailwind: %w\n%s", err, stderr.String())
	}
	return os.ReadFile(out.Name())
}

func buildJS(entry string) ([]byte, error) {
	res := api.Build(api.BuildOptions{
		EntryPoints:       []string{entry},
		Bundle:            true,
		Format:            api.FormatIIFE,
		Target:            api.ES2022,
		MinifyWhitespace:  true,
		MinifyIdentifiers: true,
		MinifySyntax:      true,
		LegalComments:     api.LegalCommentsNone,
		Write:             false,
		LogLevel:          api.LogLevelSilent,
	})
	if len(res.Errors) > 0 {
		msgs := api.FormatMessages(res.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage})
		return nil, fmt.Errorf("esbuild:\n%s", strings.Join(msgs, "\n"))
	}
	if len(res.OutputFiles) != 1 {
		return nil, fmt.Errorf("esbuild: %d output files, want 1", len(res.OutputFiles))
	}
	return res.OutputFiles[0].Contents, nil
}

// writeDist replaces web/static/dist with the fingerprinted files and their manifest.
func writeDist(files map[string][]byte) error {
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		return err
	}
	old, err := os.ReadDir(distDir)
	if err != nil {
		return err
	}
	for _, e := range old {
		if e.Name() != ".gitkeep" {
			if err := os.Remove(filepath.Join(distDir, e.Name())); err != nil {
				return err
			}
		}
	}
	manifest := map[string]string{}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		b := files[name]
		sum := sha256.Sum256(b)
		ext := filepath.Ext(name)
		hashed := strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:])[:10] + ext
		if err := os.WriteFile(filepath.Join(distDir, hashed), b, 0o644); err != nil { //nolint:gosec // public assets
			return err
		}
		manifest[name] = hashed
		fmt.Printf("  %-24s %7d bytes, %6d gzipped\n", hashed, len(b), gzipSize(b))
	}
	m, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(distDir, "manifest.json"), append(m, '\n'), 0o644) //nolint:gosec // public
}

func gzipSize(b []byte) int {
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Len()
}
