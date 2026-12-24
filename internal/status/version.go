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

// Version is the version read from url, or "" when there is none to show.
func (c *Checker) Version(url string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.versions[url]
}

// VersionTargets is every version URL the dashboard has, each once.
func VersionTargets(d *dashboard.Dashboard) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range d.Entries() {
		for _, env := range e.Envs {
			if u := e.VersionURL(env); u != "" && !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	return out
}

// readVersion asks url for its version, with the same limits as a check. A failure forgets the last one: an old
// version shown as the running one would be wrong.
func (c *Checker) readVersion(ctx context.Context, url string, timeout time.Duration) {
	v := c.fetchVersion(ctx, url, timeout)
	c.mu.Lock()
	defer c.mu.Unlock()
	if v == "" {
		delete(c.versions, url)
		return
	}
	c.versions[url] = v
}

func (c *Checker) fetchVersion(ctx context.Context, url string, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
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
	var body struct {
		Release any `json:"release"`
		Version any `json:"version"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&body) != nil {
		return ""
	}
	for _, v := range []any{body.Release, body.Version} {
		if s, ok := v.(string); ok {
			if s = tidy(s); s != "" {
				return s
			}
		}
	}
	return ""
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
