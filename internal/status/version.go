package status

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/adegoodyer/binnacle/internal/dashboard"
)

// versionText is what a version may look like: v1.2.3, 2026.12.1, a build's commit. Anything else isn't shown.
var versionText = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,39}$`)

// commit is a full commit hash, shown by its first eight characters.
var commit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// maxVersionBody is the most of a version's answer read - some send their whole status with it.
const maxVersionBody = 64 << 10

// Version is the version read from src, or "" when there is none to show.
func (c *Checker) Version(src dashboard.VersionSource) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.versions[src]
}

// VersionTargets is every version source the dashboard has, each once.
func VersionTargets(d *dashboard.Dashboard) []dashboard.VersionSource {
	seen := map[dashboard.VersionSource]bool{}
	var out []dashboard.VersionSource
	for _, e := range d.Entries() {
		envs := e.Envs
		if len(envs) == 0 {
			envs = []string{""} // a single link
		}
		for _, env := range envs {
			if src := e.VersionSource(env); src.URL != "" && !seen[src] {
				seen[src] = true
				out = append(out, src)
			}
		}
	}
	return out
}

// readVersion asks src for its version, with the same limits as a check. A failure forgets the last one: an old
// version shown as the running one would be wrong.
func (c *Checker) readVersion(ctx context.Context, src dashboard.VersionSource, timeout time.Duration) {
	v := c.fetchVersion(ctx, src, timeout)
	c.mu.Lock()
	defer c.mu.Unlock()
	if v == "" {
		delete(c.versions, src)
		return
	}
	c.versions[src] = v
}

func (c *Checker) fetchVersion(ctx context.Context, src dashboard.VersionSource, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", c.agent)
	res, err := c.client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return ""
	}
	var body any
	if json.NewDecoder(io.LimitReader(res.Body, maxVersionBody)).Decode(&body) != nil {
		return ""
	}
	fields := []string{"release", "version"}
	if src.Field != "" {
		fields = []string{src.Field}
	}
	for _, f := range fields {
		if v := tidy(at(body, f)); v != "" {
			return v
		}
	}
	return ""
}

// at is the text at path in a decoded JSON answer, the names between its dots matched without regard to case, or ""
// when there is none.
func at(body any, path string) string {
	for name := range strings.SplitSeq(path, ".") {
		m, ok := body.(map[string]any)
		if !ok {
			return ""
		}
		if v, ok := m[name]; ok {
			body = v
			continue
		}
		body = nil
		for k, v := range m {
			if strings.EqualFold(k, name) {
				body = v
				break
			}
		}
	}
	s, _ := body.(string)
	return s
}

// tidy is a version as the page shows it: an image tag's sha- goes and a full commit is cut to eight characters.
func tidy(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "sha-")
	if commit.MatchString(s) {
		s = s[:8]
	}
	if !versionText.MatchString(s) {
		return ""
	}
	return s
}
