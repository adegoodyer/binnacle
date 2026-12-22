package http

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
)

// scriptTag finds every <script ...>...</script>; the ones without src are inline.
var (
	scriptTag = regexp.MustCompile(`(?is)<script(\s[^>]*)?>(.*?)</script>`)
	hasSrc    = regexp.MustCompile(`(?i)\ssrc\s*=`)
)

// inlineScripts returns the body of every inline script in an HTML document or template.
func inlineScripts(html string) []string {
	var out []string
	for _, m := range scriptTag.FindAllStringSubmatch(html, -1) {
		if hasSrc.MatchString(m[1]) {
			continue
		}
		out = append(out, m[2])
	}
	return out
}

// scriptHashes reads every template under dir and returns the CSP source ('sha256-...') of each inline script,
// sorted, without duplicates. An inline script must be static text: a template action inside one would make the
// browser's bytes differ from the hashed ones, so it is refused here, at start-up, instead of failing in a browser.
func scriptHashes(fsys fs.FS, dir string) ([]string, error) {
	seen := map[string]bool{}
	err := fs.WalkDir(fsys, dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
			return err
		}
		b, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		for _, s := range inlineScripts(string(b)) {
			if strings.Contains(s, "{{") {
				return fmt.Errorf("%s: an inline script holds a template action - move the value to a data- attribute", path)
			}
			seen[cspHash(s)] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(seen))
	for h := range seen {
		hashes = append(hashes, h)
	}
	sort.Strings(hashes)
	return hashes, nil
}

func cspHash(script string) string {
	sum := sha256.Sum256([]byte(script))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// contentSecurityPolicy starts at default-src 'self' and allows each inline script by its hash; links to other
// hosts are navigations, not loads, so no other origin is needed.
func contentSecurityPolicy(hashes []string) string {
	script := "'self'"
	if len(hashes) > 0 {
		script += " " + strings.Join(hashes, " ")
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src " + script,
		"style-src 'self'",
		"img-src 'self'",
		"font-src 'self'",
		"connect-src 'self'",
		"manifest-src 'self'",
		"worker-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}
